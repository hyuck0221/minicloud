package main

import (
	"context"
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
)

//go:embed web/*
var assets embed.FS

func authenticatedFiles(s Store, changes *updates, auth *devices) http.Handler {
	routes := fileRoutes(s, changes)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && (r.URL.Path == "/api/device/start" || r.URL.Path == "/api/device/finish") {
			auth.connect(w, r)
			return
		}
		session, keys := auth.authenticate(r)
		if session == nil {
			http.Error(w, "Mac에서 연결을 승인하세요.", 401)
			return
		}
		ctx, cancel := context.WithCancel(context.WithValue(r.Context(), clientKey{}, session))
		stop := context.AfterFunc(session.ctx, cancel)
		defer stop()
		defer cancel()
		r = r.WithContext(ctx)
		if r.Method == "POST" {
			if readSealed(w, r, b64.EncodeToString(keys[:32])) != nil || ctx.Err() != nil {
				http.Error(w, "암호화된 요청을 확인할 수 없습니다.", 400)
				return
			}
		}
		if r.URL.Path != "/api/events" && r.URL.Path != "/api/turn" {
			out := &encryptedResponse{ResponseWriter: w, ctx: ctx, password: b64.EncodeToString(keys[32:])}
			if r.Method == "POST" && r.URL.Path == "/api/device/qr" {
				auth.qr(out, r)
			} else if changes.installer != nil && (r.URL.Path == "/api/update" || strings.HasPrefix(r.URL.Path, "/api/update/")) {
				changes.installer.serve(out, r)
			} else {
				routes.ServeHTTP(out, r)
			}
			out.finish()
			return
		}
		routes.ServeHTTP(w, r)
	})
}
func webHandler(port int, next http.Handler) http.Handler {
	address := loopback(port)
	updateProbe := os.Getenv("MINICLOUD_UPDATE_PROBE")
	localhost := "localhost:" + strconv.Itoa(port)
	if port == 80 {
		address = "127.0.0.1"
		localhost = "localhost"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("Referrer-Policy", "no-referrer")
		// Reject arbitrary DNS names even when they resolve to loopback.
		if r.Host != address && r.Host != localhost {
			http.Error(w, "허용되지 않는 호스트입니다.", 403)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			origin := r.Header.Get("Origin")
			site := r.Header.Get("Sec-Fetch-Site")
			if (origin != "" && origin != "http://"+r.Host) || (site != "" && site != "same-origin" && site != "none") {
				http.Error(w, "다른 사이트에서 파일에 접근할 수 없습니다.", 403)
				return
			}
		}
		if r.Method == "GET" {
			switch r.URL.Path {
			case "/api/health":
				if updateProbe != "" && r.Header.Get("X-Minicloud-Probe") == updateProbe {
					h.Set("X-Minicloud-Version", hostVersion)
				}
				io.WriteString(w, "minicloud-ok")
				return
			case "/", "/age.js", "/secure.js", "/app.js", "/search.js", "/style.css", "/favicon.svg", "/icons.svg", "/landscape.webp":
				name := r.URL.Path
				if name == "/" {
					name = "/index.html"
				}
				b, _ := assets.ReadFile("web" + name)
				h.Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
				w.Write(b)
				return
			}
		}
		if r.Method != "GET" && (r.Method != "POST" || r.Header.Get("X-Minicloud") != "1") {
			http.Error(w, "허용되지 않는 요청입니다.", 403)
			return
		}

		next.ServeHTTP(w, r)
	})
}
func fileRoutes(s Store, changes *updates) http.Handler {
	queue := &changes.queue
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := changes.installer; u != nil && r.Method == "POST" {
			// Finish in-flight file mutations before the installer stops the server.
			u.mutations.RLock()
			defer u.mutations.RUnlock()
			if u.stopping {
				http.Error(w, "호스트 재시작 중입니다.", http.StatusServiceUnavailable)
				return
			}
		}
		h := w.Header()
		q := r.URL.Query()
		p := q.Get("path")
		action := r.Method + " " + r.URL.Path
		switch action {
		case "GET /api/storage":
			h.Set("X-Storage-ID", s.storageID)
			s.storage(w)
			return
		case "GET /api/trash":
			items := []deletedItem{}
			matches := nameMatcher(q.Get("q"))
			for _, f := range s.index() {
				if matches(f.Name) {
					if !f.Dir && f.Encrypted == nil {
						if encrypted, err := s.fileEncryption(f.Path); err == nil {
							f.Encrypted, f.EncryptionWarning = &encrypted, s.defaultEncrypted && !encrypted
						}
					}
					items = append(items, f)
				}
			}
			h.Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(items)
			return
		case "GET /api/events":
			changes.events(w, r)
			return
		case "POST /api/queue":
			queue.enqueue(w, r, s)
			return
		case "GET /api/turn", "POST /api/cancel":
			queue.control(w, q.Get("id"), r.Method == "POST", client(r))
			return
		case "POST /api/upload":
			queue.receive(w, r, s, changes)
			return
		case "POST /api/change":
			s.change(w, r, changes)
			return
		case "POST /api/encryption":
			s.changeEncryption(w, r, changes)
			return
		case "GET /api/annotations", "POST /api/annotations":
			s.annotations(w, r, changes)
			return
		case "GET /api/categories":
			s.listCategories(w, r, changes)
			return
		case "POST /api/categories/unlink":
			s.unlinkCategory(w, r, changes)
			return
		case "POST /api/categories/manage":
			s.manageCategories(w, r, changes)
			return
		case "GET /api/archive":
			s.archive(w, r)
			return
		}
		if !s.check(p, action == "GET /api/download" || action == "GET /api/preview") {
			http.Error(w, "접근할 수 없는 경로입니다.", 400)
			return
		}
		switch action {
		case "GET /api/search", "POST /api/search":
			changes.search.respond(s, w, r, p)
			return
		case "GET /api/files":
			matches := nameMatcher(q.Get("q"))
			items := []Entry{}
			e := s.walkContext(r.Context(), p, q.Get("q") != "" || q.Get("recursive") == "1", func(n string, i fs.FileInfo) {
				if (q.Get("folders") != "1" || i.IsDir()) && matches(i.Name()) {
					items = append(items, s.entry(n, i))
				}
			})
			if e != nil {
				http.Error(w, "폴더를 읽을 수 없습니다.", 500)
				return
			}
			h.Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(items)
		case "POST /api/folder":
			name := q.Get("name")
			if !valid(name) {
				http.Error(w, "이름을 확인하세요. 숨김 이름과 경로 구분자는 사용할 수 없습니다.", 400)
				return
			}
			n := path.Join(p, name)
			changes.write.Lock()
			e := fs.ErrInvalid
			if s.check(p, false) {
				e = s.Mkdir(n, 0700)
			}
			changes.write.Unlock()
			if e != nil {
				http.Error(w, "폴더를 만들 수 없습니다. 휴지통을 포함한 이름 중복과 권한을 확인하세요.", 409)
				return
			}
			changes.changed(s, n)
			w.WriteHeader(201)
		case "GET /api/preview", "GET /api/download":
			s.sendFile(w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func (s Store) sendFile(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")

	h := w.Header()
	f, e := s.Open(p)
	if e != nil {
		http.Error(w, "파일을 열 수 없습니다.", 404)
		return
	}
	defer f.Close()
	if r.URL.Path == "/api/preview" {
		s.preview(w, r, p, f)
		return
	}
	src, size, e := s.reader(f)
	if e != nil {
		http.Error(w, corrupt.Error(), 422)
		return
	}
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(p)}))
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	if n, e := io.Copy(w, src); e != nil || n != size {
		panic(http.ErrAbortHandler)
	}
}
