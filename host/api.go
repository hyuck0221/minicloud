package main

import (
	"embed"
	"encoding/json"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

//go:embed web/*
var assets embed.FS

func handler(s Store, port int, proxyHost string) http.Handler {
	return serveFiles(s, port, proxyHost, &updates{next: make(chan struct{})})
}
func serveFiles(s Store, port int, proxyHost string, changes *updates) http.Handler {
	address := loopback(port)
	localhost := "localhost:" + strconv.Itoa(port)
	if port == 80 {
		address = "127.0.0.1"
		localhost = "localhost"
	}
	queue := new(uploadQueue)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("Referrer-Policy", "no-referrer")
		// Reject arbitrary DNS names even when they resolve to loopback.
		local := r.Host == address || r.Host == localhost
		trustedProxy := proxyHost != "" && strings.EqualFold(proxyHost, r.Host)
		if !local && !trustedProxy {
			http.Error(w, "허용되지 않는 호스트입니다.", 403)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			origin := r.Header.Get("Origin")
			site := r.Header.Get("Sec-Fetch-Site")
			scheme := "http://"
			if !local {
				scheme = "https://"
			}
			if (origin != "" && origin != scheme+r.Host) || (site != "" && site != "same-origin" && site != "none") {
				http.Error(w, "다른 사이트에서 파일에 접근할 수 없습니다.", 403)
				return
			}
		}
		if r.Method == "GET" {
			switch r.URL.Path {
			case "/api/health":
				io.WriteString(w, "minicloud-ok")
				return
			case "/", "/app.js", "/search.js", "/style.css", "/favicon.svg":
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
			queue.control(w, q.Get("id"), r.Method == "POST")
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
			f, e := s.Open(p)
			if e != nil {
				http.Error(w, "파일을 열 수 없습니다.", 404)
				return
			}
			defer f.Close()
			if action == "GET /api/preview" {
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
			if _, e = io.Copy(w, src); e != nil {
				panic(http.ErrAbortHandler)
			}
		default:
			http.NotFound(w, r)
		}
	})
}
