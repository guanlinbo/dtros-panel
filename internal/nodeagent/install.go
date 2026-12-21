package nodeagent

import (
	_ "embed"
	"strings"
)

// InstallScript 是面板提供的节点一键安装脚本。
//
//go:embed install.sh
var InstallScript []byte

func quote(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }

// InstallCommand 生成可直接粘贴到 VPS 的安装命令。令牌只经环境变量传入，安装时即被换发作废。
func InstallCommand(origin, id, token string) string {
	origin = strings.TrimRight(origin, "/")
	return "curl -fsSL " + quote(origin+"/api/v1/node/install.sh") + " | sudo DTROS_NODE_TOKEN=" + quote(token) +
		" bash -s -- --panel " + quote(origin) + " --id " + quote(id)
}
