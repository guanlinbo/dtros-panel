// seal 以 age 格式加密或解密备份流，见决策 0019。
//
//	seal keygen                       私钥写到标准输出（含公钥注释），只在离线机器上执行
//	seal recipient -i 私钥文件        输出对应公钥
//	seal encrypt [-r 公钥]...         标准输入加密到标准输出；无 -r 时读 DTROS_BACKUP_RECIPIENTS
//	seal decrypt -i 私钥文件          标准输入解密到标准输出
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"dtros.panel/backend/internal/platform/seal"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func run(args []string, stdin io.Reader, stdout io.Writer, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New("usage: seal keygen | recipient -i FILE | encrypt [-r KEY]... | decrypt -i FILE")
	}
	fs := flag.NewFlagSet("seal "+args[0], flag.ContinueOnError)
	var recipients multi
	identity := fs.String("i", "", "私钥文件")
	if args[0] == "encrypt" {
		fs.Var(&recipients, "r", "后量子公钥 age1pq1…，可重复")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	out := bufio.NewWriterSize(stdout, 1<<16)
	var err error
	switch args[0] {
	case "keygen":
		var pub string
		if pub, err = seal.Keygen(out, time.Now()); err == nil {
			fmt.Fprintln(os.Stderr, "public key:", pub)
		}
	case "recipient", "decrypt":
		var f *os.File
		if *identity == "" {
			return errors.New("-i identity file required")
		}
		if f, err = os.Open(*identity); err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		if args[0] == "decrypt" {
			err = seal.Decrypt(out, stdin, f)
			break
		}
		var pubs []string
		if pubs, err = seal.Recipients(f); err == nil {
			_, err = fmt.Fprintln(out, strings.Join(pubs, "\n"))
		}
	case "encrypt":
		list := strings.Join(recipients, ",")
		if list == "" {
			list = getenv("DTROS_BACKUP_RECIPIENTS")
		}
		rs, perr := seal.ParseRecipients(list)
		if perr != nil {
			return perr
		}
		err = seal.Encrypt(out, stdin, rs)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
	if err != nil {
		return err
	}
	return out.Flush()
}
