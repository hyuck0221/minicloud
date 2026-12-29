package main

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
	"unicode"
	"unicode/utf8"

	"filippo.io/age"
	"golang.org/x/sys/unix"
)

type Entry struct {
	Name, Path, Version string
	Dir                 bool
	Size, Modified      int64
	Encrypted           *bool
	EncryptionWarning   bool
}

func (s Store) entry(p string, i fs.FileInfo) Entry {
	e := Entry{Name: i.Name(), Path: p, Version: revision(i), Dir: i.IsDir(), Size: i.Size(), Modified: i.ModTime().UnixMilli()}
	if !e.Dir {
		if encrypted, err := s.fileEncryption(p); err == nil {
			e.Encrypted, e.EncryptionWarning = &encrypted, s.defaultEncrypted && !encrypted
		}
	}
	return e
}

func valid(name string) bool {
	return name != "" && len(name) <= 255 && utf8.ValidString(name) && name[0] != '.' && !strings.ContainsAny(name, "/\\:") && strings.IndexFunc(name, unicode.IsControl) < 0
}
func regular(i fs.FileInfo) bool { return i.Mode().IsRegular() && i.Sys().(*syscall.Stat_t).Nlink == 1 }
func (s Store) check(p string, file bool) bool {
	if p == "" {
		return !file
	}
	if !fs.ValidPath(p) {
		return false
	}
	current := "."
	for _, part := range strings.Split(p, "/") {
		if !valid(part) {
			return false
		}
		current = path.Join(current, part)
		i, e := s.Lstat(current)
		if e != nil || s.hidden(i) {
			return false
		}
		if file && current == p {
			return regular(i)
		}
		if !i.IsDir() {
			return false
		}
	}
	return !file
}
func (s Store) walk(p string, recursive bool, visit func(string, fs.FileInfo)) error {
	return fs.WalkDir(s.FS(), path.Clean(p), func(n string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if n == path.Clean(p) {
			return nil
		}
		if valid(d.Name()) {
			i, e := d.Info()
			if e != nil {
				return e
			}
			if s.hidden(i) {
				if i.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if i.IsDir() || regular(i) {
				visit(n, i)
			}
			if recursive {
				return nil
			}
		}
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
}
func (s Store) usage() (int64, int, error) {
	count := 0
	var size int64
	s.trash = nil // Physical usage includes items in the trash.
	e := s.walk("", true, func(_ string, i fs.FileInfo) {
		if !i.IsDir() {
			count++
			size += i.Size()
		}
	})
	return size, count, e
}

// Both names are in the same directory. Publish atomically without replacing an existing item.
func publish(root *os.Root, tmp, dest string) error {
	dir, err := root.Open(path.Dir(dest))
	if err != nil {
		return err
	}
	defer dir.Close()
	fd := int(dir.Fd())
	return unix.RenameatxNp(fd, path.Base(tmp), fd, path.Base(dest), unix.RENAME_EXCL)
}

func (s Store) stage(p string, body io.Reader, commit func(string) error) error {
	return s.stageWithEncryption(p, body, s.defaultEncrypted, commit)
}

const fileEncryptionAttr = "com.minicloud.file-encryption"
const ageHeader = "age-encryption.org/"

func encryptedFile(f *os.File) (bool, error) {
	var marker [1]byte
	n, err := unix.Fgetxattr(int(f.Fd()), fileEncryptionAttr, marker[:])
	if err == nil {
		if n != 1 || (marker[0] != 0 && marker[0] != 1) {
			return false, corrupt
		}
		return marker[0] == 1, nil
	}
	if !errors.Is(err, unix.ENOATTR) && !errors.Is(err, unix.ENOTSUP) {
		return false, err
	}
	// Legacy minicloud files used the standard age envelope without an attribute.
	var header [len(ageHeader)]byte
	_, err = f.ReadAt(header[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return false, err
	}
	return bytes.Equal(header[:], []byte(ageHeader)), nil
}

func (s Store) fileEncryption(p string) (bool, error) {
	f, err := s.Open(p)
	if err != nil {
		return false, err
	}
	defer f.Close()
	return encryptedFile(f)
}

func (s Store) stageWithEncryption(p string, body io.Reader, encrypted bool, commit func(string) error) error {
	if encrypted && s.key == nil {
		return keyError
	}
	tmp := path.Join(path.Dir(p), ".upload-"+rand.Text())
	f, e := s.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer s.Remove(tmp)
	defer f.Close()
	if encrypted {
		w, e := age.Encrypt(f, s.key.Recipient())
		if e != nil {
			return e
		}
		if _, e = io.Copy(w, body); e != nil {
			return e
		}
		if e = w.Close(); e != nil {
			return e
		}
	} else if _, e = io.Copy(f, body); e != nil {
		return e
	}
	var mark byte
	if encrypted {
		mark = 1
	}
	if err := unix.Fsetxattr(int(f.Fd()), fileEncryptionAttr, []byte{mark}, 0); err != nil {
		if !errors.Is(err, unix.ENOTSUP) {
			return err
		}
		// Volumes without extended attributes can still store unambiguous formats.
		if inferred, detectErr := encryptedFile(f); detectErr != nil || inferred != encrypted {
			return err
		}
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return commit(tmp)
}

var corrupt = errors.New("복호화 실패. 파일 손상 또는 키를 확인하세요.")

func (s Store) reader(f *os.File) (io.Reader, int64, error) {
	info, e := f.Stat()
	if e != nil || !regular(info) {
		return nil, 0, fs.ErrInvalid
	}
	encrypted, e := encryptedFile(f)
	if e != nil {
		return nil, 0, e
	}
	if !encrypted {
		return f, info.Size(), nil
	}
	if s.key == nil {
		return nil, 0, corrupt
	}
	// Authenticate the complete stream before sending headers. No plaintext spool.
	first, e := age.Decrypt(f, s.key)
	if e != nil {
		return nil, 0, corrupt
	}
	n, e := io.Copy(io.Discard, first)
	if e != nil {
		return nil, 0, corrupt
	}
	if _, e = f.Seek(0, 0); e != nil {
		return nil, 0, e
	}
	second, e := age.Decrypt(f, s.key)
	if e != nil {
		return nil, 0, corrupt
	}
	return second, n, nil
}
