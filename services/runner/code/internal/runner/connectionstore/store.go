// Package connectionstore isolates Runner credentials from ordinary metadata.
package connectionstore

import (
	"errors"
	"os"
	"path/filepath"
)

type FileStore struct{ Path string }

func NewFileStore(root, provider string) (*FileStore, error) {
	if !filepath.IsAbs(root) || (provider != "github" && provider != "linear") {
		return nil, errors.New("absolute Runner connection root required")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	return &FileStore{Path: filepath.Join(root, provider+".json")}, nil
}
func (s *FileStore) Load() ([]byte, error) {
	info, err := os.Lstat(s.Path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 64<<10 {
		return nil, errors.New("provider credential file must be a private regular file")
	}
	return os.ReadFile(s.Path)
}
func (s *FileStore) Save(data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(s.Path), ".connection-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(name, s.Path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(s.Path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
