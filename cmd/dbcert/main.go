// dbcert 为 Compose 内的 PostgreSQL 签发私有 CA 与服务端证书，见决策 0018。
// 可重复执行；只输出指纹与到期时间，不输出私钥。
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"dtros.panel/backend/internal/platform/dbtls"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("dbcert", flag.ContinueOnError)
	ca := fs.String("ca", "/ca", "CA 私钥与证书目录，只挂载给本命令")
	server := fs.String("tls", "/tls", "服务端私钥与证书目录，只挂载给数据库")
	trust := fs.String("trust", "/trust", "CA 证书目录，挂载给客户端")
	hosts := fs.String("host", "postgres,localhost,127.0.0.1", "服务端证书主机名与 IP，逗号分隔")
	owner := fs.String("owner", "70:70", "服务端文件属主 UID:GID，空串不修改")
	rotate := fs.Bool("rotate", false, "强制重签服务端证书")
	if err := fs.Parse(args); err != nil {
		return err
	}
	o := dbtls.Options{CADir: *ca, ServerDir: *server, TrustDir: *trust, UID: -1, GID: -1, Rotate: *rotate}
	for _, h := range strings.Split(*hosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			o.Hosts = append(o.Hosts, h)
		}
	}
	if *owner != "" {
		u, g, ok := strings.Cut(*owner, ":")
		uid, err1 := strconv.Atoi(u)
		gid, err2 := strconv.Atoi(g)
		if !ok || err1 != nil || err2 != nil || uid < 0 || gid < 0 {
			return errors.New("owner must be UID:GID")
		}
		o.UID, o.GID = uid, gid
	}
	r, err := dbtls.Ensure(o)
	if err != nil {
		return err
	}
	fmt.Printf("ca issued=%v sha256=%s\nserver issued=%v sha256=%s expires=%s\n",
		r.CAIssued, r.CAFingerprint, r.ServerIssued, r.ServerFingerprint, r.ServerExpires.UTC().Format("2006-01-02"))
	return nil
}
