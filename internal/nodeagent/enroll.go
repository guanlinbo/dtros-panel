package nodeagent

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"dtros.panel/backend/internal/nodes"
)

// Enroll 用安装命令中的一次性令牌换发新令牌并写入令牌文件，确认后面板撤销其余凭证，
// 安装命令留在终端历史中的令牌随即失效。写入或确认失败时旧令牌仍可用于重试。
func Enroll(ctx context.Context, panel, token, file string) error {
	panel = strings.TrimRight(panel, "/")
	if err := checkPanel(panel); err != nil {
		return err
	}
	token = strings.TrimSpace(token)
	if !validToken(token) {
		return errors.New("invalid node token")
	}
	client := panelClient()
	defer client.CloseIdleConnections()
	var renewed nodes.Renewed
	if err := panelCall(ctx, client, http.MethodPost, panel, token, "credential", nil, &renewed); err != nil {
		return err
	}
	if !validToken(renewed.Token) {
		return errors.New("invalid renewed token")
	}
	if err := writeSecret(file, []byte(renewed.Token+"\n")); err != nil {
		return errors.New("cannot write node token file")
	}
	return panelCall(ctx, client, http.MethodPost, panel, renewed.Token, "credential/confirm", nil, nil)
}

// writeSecret 原子写入 0600 文件。
func writeSecret(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err = tmp.Chmod(0600); err == nil {
		if _, err = tmp.Write(data); err == nil {
			err = tmp.Sync()
		}
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
