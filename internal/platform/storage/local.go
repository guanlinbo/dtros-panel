// Package storage 保存附件等二进制对象。业务只依赖 Store 接口，当前实现为本地目录。
package storage

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Store 按随机键保存和读取对象。键由 Put 生成，调用方不能指定路径。
type Store interface {
	Put(data []byte) (string, error)
	Open(key string) (io.ReadCloser, error)
	Delete(key string) error
}

// Local 把对象写入单一目录。先写临时文件并同步，再原子改名，避免读到半个文件。
type Local struct{ dir string }

func NewLocal(dir string) (*Local, error) {
	if dir == "" {
		return nil, errors.New("storage directory required")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil, errors.New("storage directory unavailable")
	}
	return &Local{dir}, nil
}

func valid(key string) bool {
	return len(key) == 26 && strings.IndexFunc(key, func(r rune) bool { return (r < 'A' || r > 'Z') && (r < '2' || r > '7') }) < 0
}

func (l *Local) Put(data []byte) (string, error) {
	key := rand.Text()
	tmp, err := os.CreateTemp(l.dir, ".upload-*")
	if err != nil {
		return "", err
	}
	// 改名成功后临时文件已不存在，删除失败可忽略。
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	return key, os.Rename(tmp.Name(), filepath.Join(l.dir, key))
}

func (l *Local) Open(key string) (io.ReadCloser, error) {
	if !valid(key) {
		return nil, os.ErrNotExist
	}
	return os.Open(filepath.Join(l.dir, key))
}

func (l *Local) Delete(key string) error {
	if !valid(key) {
		return os.ErrNotExist
	}
	return os.Remove(filepath.Join(l.dir, key))
}
