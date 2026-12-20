package mail

import (
	"context"
	"errors"
	"time"

	gomail "github.com/wneessen/go-mail"

	"dtros.panel/backend/internal/platform/config"
)

type SMTP struct{ cfg config.Config }

func New(c config.Config) (SMTP, error) {
	if c.SMTPHost == "" || c.SMTPFrom == "" || c.SMTPPort < 1 || c.SMTPPort > 65535 {
		return SMTP{}, errors.New("invalid SMTP configuration")
	}
	if c.SMTPPlain && (c.SMTPUser != "" || c.SMTPPassword != "" || (c.SMTPHost != "mailpit" && c.SMTPHost != "localhost" && c.SMTPHost != "127.0.0.1")) {
		return SMTP{}, errors.New("plaintext SMTP only permitted for local sink")
	}
	return SMTP{cfg: c}, nil
}
func (s SMTP) Send(ctx context.Context, address, purpose, code string) error {
	operation := map[string]string{"register": "注册", "reset": "重置密码", "change": "更改邮箱"}[purpose]
	return s.SendText(ctx, address, "DTROS "+operation+"验证码", "您的"+operation+"验证码是 "+code+"，10 分钟内有效。请勿转发。")
}

// SendText 发送纯文本邮件，供验证码与通知共用。
func (s SMTP) SendText(ctx context.Context, address, subject, body string) error {
	c := s.cfg
	policy := gomail.TLSMandatory
	if c.SMTPPlain {
		policy = gomail.NoTLS
	}
	opts := []gomail.Option{gomail.WithPort(c.SMTPPort), gomail.WithTLSPolicy(policy), gomail.WithTimeout(10 * time.Second)}
	if c.SMTPUser != "" {
		opts = append(opts, gomail.WithSMTPAuth(gomail.SMTPAuthPlain), gomail.WithUsername(c.SMTPUser), gomail.WithPassword(c.SMTPPassword))
	}
	client, err := gomail.NewClient(c.SMTPHost, opts...)
	if err != nil {
		return err
	}
	m := gomail.NewMsg()
	if err = m.From(c.SMTPFrom); err != nil {
		return err
	}
	if err = m.To(address); err != nil {
		return err
	}
	m.Subject(subject)
	m.SetBodyString(gomail.TypeTextPlain, body)
	return client.DialAndSendWithContext(ctx, m)
}
