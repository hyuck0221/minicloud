package main

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

var fileKinds = func() map[string]string {
	kinds := map[string]string{}
	for k, list := range map[string]string{
		"image":    "png webp heic avif gif jpg jpeg bmp tif tiff svg",
		"document": "pdf doc docx xls xlsx ppt pptx hwp hwpx txt md csv rtf pages numbers key odt",
		"video":    "mov mp4 webm avi mkv m4v", "audio": "mp3 wav flac m4a ogg aac",
		"archive": "zip rar 7z tar gz bz2 xz tgz zst alz egg",
	} {
		for _, ext := range strings.Fields(list) {
			kinds[ext] = k
		}
	}
	return kinds
}()

type queryTerm struct {
	word    string
	initial bool
}

func terms(q string) []queryTerm {
	var words []queryTerm
	for _, w := range strings.Fields(fold(q)) {
		initial := true
		for _, r := range w {
			if !slices.Contains(consonants, r) {
				initial = false
				break
			}
		}
		words = append(words, queryTerm{w, initial})
	}
	return words
}

// Non-paginated legacy, category and trash views share filename semantics.
func nameMatcher(q string) func(string) bool {
	q = fold(strings.TrimSpace(q))
	words := terms(q)
	return func(name string) bool {
		if len(words) == 0 {
			return true
		}
		n := fold(name)
		a := record{name: n, initial: initials(n)}
		return a.rank(q, words) > 0
	}
}
func (a *record) rank(q string, words []queryTerm) int {
	if len(words) == 0 {
		return 1
	}
	if a.name == q {
		return 6
	}
	if a.ext != "" && strings.TrimSuffix(a.name, "."+a.ext) == q {
		return 5
	}
	if strings.HasPrefix(a.name, q) {
		return 4
	}
	score := 3
	for _, t := range words {
		switch {
		case strings.Contains(a.name, t.word):
		case strings.Contains(a.parent, t.word):
			score = min(score, 2)
		case t.initial && (strings.Contains(a.initial, t.word) || strings.Contains(a.parentInitial, t.word)):
			score = 1
		default:
			return 0
		}
	}
	return score
}

type searchPage struct {
	Files       []Entry
	Total, Page int
}
type hit struct {
	*record
	score int
}

const pageSize = 50

func (x *searchIndex) respond(s Store, w http.ResponseWriter, r *http.Request, root string) {
	params := r.URL.Query()
	var invalid bool
	number := func(k string) int64 {
		v := params.Get(k)
		if v == "" {
			return 0
		}
		n, e := strconv.ParseInt(v, 10, 64)
		if e != nil || n < 0 {
			invalid = true
		}
		return n
	}
	page := int(number("page"))
	low, high, since, before := number("min"), number("max"), number("since"), number("before")
	if params.Has("min") && params.Has("max") && (params.Get("min") == "" || low >= high) {
		http.Error(w, "최소 크기는 최대 크기보다 작아야 합니다.", http.StatusBadRequest)
		return
	}
	q := fold(strings.TrimSpace(params.Get("q")))
	words := terms(q)
	kind, ext := params.Get("type"), strings.TrimPrefix(fold(strings.TrimSpace(params.Get("ext"))), ".")
	order := params.Get("sort")
	desc := params.Get("desc") == "1"
	if invalid || len(q) > 2048 || len(words) > 32 || len(ext) > 255 {
		http.Error(w, "검색 조건을 확인하세요.", 400)
		return
	}
	var favorites map[uint64]bool
	if r.Method == "POST" {
		var ids []string
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&ids) != nil {
			http.Error(w, "즐겨찾기를 확인하세요.", 400)
			return
		}
		favorites = map[uint64]bool{}
		for _, id := range ids {
			if n, err := strconv.ParseUint(id, 16, 64); err == nil {
				favorites[n] = true
			}
		}
	}
	direct := params.Get("scope") == "direct"
	entries, err := x.snapshot(r.Context(), s, root, direct)
	if err != nil {
		http.Error(w, "검색 목록을 읽을 수 없습니다.", 500)
		return
	}

	recent := params.Get("recent") == "1"
	prefix := root
	if root != "" {
		prefix += "/"
	}
	browse := params.Get("browse") == "1"
	compare := func(a, b hit) int {
		if browse && a.dir != b.dir {
			if a.dir {
				return -1
			}
			return 1
		}
		var c int
		switch order {
		case "Name":
			c = cmp.Compare(a.name, b.name)
		case "Size":
			c = cmp.Compare(a.size, b.size)
		case "Modified":
			c = cmp.Compare(a.modified, b.modified)
		default:
			c = cmp.Compare(b.score, a.score)
			if c == 0 {
				c = cmp.Compare(b.modified, a.modified)
			}
			if c != 0 {
				return c
			}
		}
		if c == 0 {
			return cmp.Compare(a.p, b.p)
		}
		if desc {
			return -c
		}
		return c
	}
	// Keep only the best results through the requested page in a max-heap.
	page = min(page, len(entries)/pageSize)
	limit := (page + 1) * pageSize
	selectOrder := compare
	if recent {
		limit = pageSize
		selectOrder = func(a, b hit) int { return cmp.Or(cmp.Compare(b.modified, a.modified), cmp.Compare(a.p, b.p)) }
	}
	hits := make([]hit, 0, min(limit, 256))
	total := 0
	for j, a := range entries {
		if j%512 == 0 && r.Context().Err() != nil {
			return
		}
		if !direct && !strings.HasPrefix(a.p, prefix) || favorites != nil && !favorites[a.id] {
			continue
		}
		if kind != "" && kind != a.kind || ext != "" && a.ext != ext {
			continue
		}
		if a.dir && (recent || low > 0 || high > 0) || a.size < low || high > 0 && a.size >= high {
			continue
		}
		if since > 0 && a.modified/1e6 < since || before > 0 && a.modified/1e6 >= before {
			continue
		}
		if score := a.rank(q, words); score > 0 {
			total++
			candidate := hit{a, score}
			if len(hits) < limit {
				hits = append(hits, candidate)
				if len(hits) == limit {
					for i := limit/2 - 1; i >= 0; i-- {
						sink(hits, i, selectOrder)
					}
				}
			} else if selectOrder(candidate, hits[0]) < 0 {
				hits[0] = candidate
				sink(hits, 0, selectOrder)
			}
		}
	}

	if recent {
		total = len(hits)
	}
	page = min(page, max(0, (total-1)/pageSize))
	start := page * pageSize
	end := min(start+pageSize, total)
	slices.SortFunc(hits, compare)
	result := searchPage{Files: []Entry{}, Total: total, Page: page}
	for _, a := range hits[start:end] {
		if r.Context().Err() != nil {
			return
		}
		if !s.check(a.p, !a.dir) {
			continue
		}
		i, e := s.Lstat(a.p)
		if e == nil && a.same(i) {
			result.Files = append(result.Files, s.entry(a.p, i))
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}

func sink(h []hit, i int, compare func(hit, hit) int) {
	for 2*i+1 < len(h) {
		j := 2*i + 1
		if j+1 < len(h) && compare(h[j+1], h[j]) > 0 {
			j++
		}
		if compare(h[i], h[j]) >= 0 {
			return
		}
		h[i], h[j] = h[j], h[i]
		i = j
	}
}
