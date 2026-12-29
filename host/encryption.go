package main

import (
	"encoding/json"
	"errors"
	"net/http"
)

func (s Store) changeEncryption(w http.ResponseWriter, r *http.Request, u *updates) {
	var op struct {
		ref
		Encrypted *bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&op) != nil || op.Encrypted == nil {
		http.Error(w, "파일과 암호화 설정을 확인하세요.", 400)
		return
	}
	u.write.Lock()
	defer u.write.Unlock()
	if !s.matches(op.Path, op.Version) {
		http.Error(w, stale.Error(), 409)
		return
	}
	f, err := s.Open(op.Path)
	if err != nil {
		http.Error(w, "파일을 열 수 없습니다.", 404)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !regular(info) || revision(info) != op.Version {
		http.Error(w, stale.Error(), 409)
		return
	}
	encrypted, err := encryptedFile(f)
	if err != nil {
		http.Error(w, "파일의 암호화 상태를 읽을 수 없습니다.", 422)
		return
	}
	if encrypted != *op.Encrypted {
		src, _, err := s.reader(f)
		if err != nil {
			http.Error(w, corrupt.Error(), 422)
			return
		}
		err = s.stageWithEncryption(op.Path, src, *op.Encrypted, func(tmp string) error {
			if !s.matches(op.Path, op.Version) {
				return stale
			}
			a, err := s.readAnnotations(f)
			if err != nil {
				return err
			}
			if a.Revision != "" || a.Memo != "" || len(a.Tags) > 0 {
				staged, err := s.Open(tmp)
				if err != nil {
					return err
				}
				defer staged.Close()
				if err := s.saveAnnotations(staged, a); err != nil {
					return err
				}
			}
			if err := s.Chtimes(tmp, info.ModTime(), info.ModTime()); err != nil {
				return err
			}
			if !s.matches(op.Path, op.Version) {
				return stale
			}
			return s.Rename(tmp, op.Path)
		})
		if errors.Is(err, stale) {
			http.Error(w, stale.Error(), 409)
			return
		}
		if err != nil {
			http.Error(w, "암호화 설정을 저장할 수 없습니다. Keychain과 저장 공간을 확인하세요.", 500)
			return
		}
		u.changed(s, op.Path)
		info, err = s.Lstat(op.Path)
		if err != nil {
			http.Error(w, stale.Error(), 409)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.entry(op.Path, info))
}
