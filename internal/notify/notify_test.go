package notify

import "testing"

func TestRender(t *testing.T) {
	out, err := render("工单 {{.subject}}", map[string]string{"subject": "<b>x</b>"})
	if err != nil || out != "工单 <b>x</b>" {
		t.Fatal(out, err)
	}
	if _, err = render("{{.missing}}", map[string]string{}); err == nil {
		t.Fatal("missing key rendered")
	}
	if _, err = render("{{.a", nil); err == nil {
		t.Fatal("bad syntax rendered")
	}
	if !eventPattern.MatchString("ticket.replied") || eventPattern.MatchString("Ticket") || !localePattern.MatchString("zh-CN") || localePattern.MatchString("zh_cn") {
		t.Fatal("patterns")
	}
}
