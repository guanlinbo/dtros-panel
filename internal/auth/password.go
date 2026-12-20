package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const prefix = "$argon2id$v=19$m=65536,t=3,p=1$"

func validPassword(value string) bool {
	return len(value) <= 256 && utf8.ValidString(value) && utf8.RuneCountInString(value) >= 12
}

func (s *Service) derive(ctx context.Context, password string, salt []byte) ([]byte, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return argon2.IDKey([]byte(password), salt, 3, 64*1024, 1, 32), nil
}

func (s *Service) hash(ctx context.Context, password string) (string, error) {
	if !validPassword(password) {
		return "", Invalid
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := s.derive(ctx, password, salt)
	if err != nil {
		return "", err
	}
	enc := base64.RawStdEncoding
	return prefix + enc.EncodeToString(salt) + "$" + enc.EncodeToString(key), nil
}

func (s *Service) matches(ctx context.Context, password, encoded string) bool {
	// 缺失用户也计算同样成本的哈希，拒绝由外部控制内存和轮数。
	a, b, ok := strings.Cut(strings.TrimPrefix(encoded, prefix), "$")
	salt, e1 := base64.RawStdEncoding.DecodeString(a)
	want, e2 := base64.RawStdEncoding.DecodeString(b)
	valid := ok && strings.HasPrefix(encoded, prefix) && e1 == nil && e2 == nil && len(salt) == 16 && len(want) == 32
	if !valid {
		salt = make([]byte, 16)
	}
	got, err := s.derive(ctx, password, salt)
	return valid && err == nil && subtle.ConstantTimeCompare(got, want) == 1
}
