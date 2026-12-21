// Package seal 以 age 格式加密备份流，只接受后量子混合接收者（决策 0019）。
// 服务器只持有公钥，私钥离线保存；产物可用官方 age CLI 解密（已用 v1.4.0 实测）。
package seal

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"filippo.io/age"
)

// Keygen 生成混合身份，把私钥（带公钥注释）写到 w，返回公钥。
func Keygen(w io.Writer, now time.Time) (string, error) {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return "", err
	}
	recipient := id.Recipient().String()
	_, err = fmt.Fprintf(w, "# created: %s\n# public key: %s\n%s\n", now.UTC().Format(time.RFC3339), recipient, id)
	return recipient, err
}

// ParseRecipients 解析以空白或逗号分隔的公钥列表，拒绝非后量子接收者与空列表。
func ParseRecipients(list string) ([]age.Recipient, error) {
	fields := strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' || r == '\r' })
	if len(fields) == 0 {
		return nil, errors.New("seal: no recipients")
	}
	rs, err := age.ParsePostQuantumRecipients(strings.NewReader(strings.Join(fields, "\n")))
	if err != nil {
		return nil, fmt.Errorf("seal: %w", err)
	}
	return rs, nil
}

// Recipients 从私钥文件推导公钥，供运营者核对服务器上配置的公钥。
func Recipients(identities io.Reader) ([]string, error) {
	ids, err := age.ParseIdentities(identities)
	if err != nil {
		return nil, fmt.Errorf("seal: %w", err)
	}
	var out []string
	for _, id := range ids {
		h, ok := id.(*age.HybridIdentity)
		if !ok {
			return nil, errors.New("seal: identity is not post-quantum")
		}
		out = append(out, h.Recipient().String())
	}
	return out, nil
}

// Encrypt 把 src 加密写入 dst。
func Encrypt(dst io.Writer, src io.Reader, recipients []age.Recipient) error {
	w, err := age.Encrypt(dst, recipients...)
	if err != nil {
		return fmt.Errorf("seal: %w", err)
	}
	if _, err = io.Copy(w, src); err != nil {
		return fmt.Errorf("seal: copy: %w", err)
	}
	return w.Close()
}

// Decrypt 用私钥解密 src 写入 dst。age 分块认证，截断或篡改会在读到该处时报错，
// 因此 dst 中可能已有部分明文；调用方必须把错误视为整体失败（恢复在单事务中进行）。
func Decrypt(dst io.Writer, src io.Reader, identities io.Reader) error {
	ids, err := age.ParseIdentities(identities)
	if err != nil {
		return fmt.Errorf("seal: %w", err)
	}
	r, err := age.Decrypt(src, ids...)
	if err != nil {
		return fmt.Errorf("seal: %w", err)
	}
	if _, err = io.Copy(dst, r); err != nil {
		return fmt.Errorf("seal: %w", err)
	}
	return nil
}
