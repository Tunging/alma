package app

import (
	"testing"
	"unicode/utf8"
)

// A "/" typed at a line's start or between words opens the picker for the
// word before the caret, not for the end of the whole draft (Discord:
// sukkk, 2026-11-29: after any text the picker showed "No prompts yet").
func TestCmpSlashCaretTrigger(t *testing.T) {
	for _, c := range []struct {
		text  string
		caret int
		ok    bool
		query string
	}{
		{"/", 1, true, ""},
		{"hello /", -1, true, ""},
		{"/hello", 1, true, ""},            // "/" typed before existing text
		{"hello /co world", 9, true, "co"}, // mid-text
		{"line one\n/ two", 10, true, ""},  // a line's start
		{"你好　/", -1, true, ""},             // after a full-width space
		{"hello/", -1, false, ""},          // inside a word
		{"a /b c", 6, false, ""},           // the caret is past the word
	} {
		head, _ := cmpSlashSplit(c.text, c.caret)
		m := cmpSlashTrigger.FindStringSubmatch(head)
		if (m != nil) != c.ok || m != nil && m[1] != c.query {
			t.Errorf("%q at %d: match=%v %q, want %v %q", c.text, c.caret, m != nil, m, c.ok, c.query)
		}
	}
}

func TestCmpSlashPickKeepsTail(t *testing.T) {
	a := New()
	pr := cmpSlashItem{kind: cmpSlashPrompt, id: "p", name: "tr", content: "Translate:"}
	got, at := a.cmpSlashPick("", pr, "/ the text", 1, func(string) bool { t.Fatal("a prompt was sent"); return true })
	if want := "Translate: the text"; got != want {
		t.Fatalf("pick = %q, want %q", got, want)
	}
	if at != len("Translate: ") {
		t.Fatalf("caret = %d", at)
	}
	got, at = a.cmpSlashPick("", pr, "intro /tr the text", 9, func(string) bool { t.Fatal("a prompt was sent"); return true })
	if want := "intro Translate: the text"; got != want || at != len("intro Translate: ") {
		t.Fatalf("mid-text pick = %q %d", got, at)
	}
}

// A prompt fills the composer instead of being sent, so prompts combine
// and work as templates (Discord: humorce); a second "/" after the first
// prompt opens the picker again. A built-in command is still sent.
func TestCmpSlashPromptFillsComposer(t *testing.T) {
	a := New()
	pr := cmpSlashItem{kind: cmpSlashPrompt, id: "p", name: "tr", content: "Translate:"}
	no := func(string) bool { t.Fatal("a prompt was sent"); return true }
	got, at := a.cmpSlashPick("", pr, "/tr", 3, no)
	if got != "Translate: " || at != len(got) {
		t.Fatalf("pick = %q %d", got, at)
	}
	head, _ := cmpSlashSplit(got+"/", at+1)
	if cmpSlashTrigger.FindStringSubmatch(head) == nil {
		t.Fatalf("no picker after %q", got+"/")
	}
	two := cmpSlashItem{kind: cmpSlashPrompt, id: "q", name: "en", content: "into English.\n"}
	got, _ = a.cmpSlashPick("", two, got+"/en", at+3, no)
	if got != "Translate: into English.\n" {
		t.Fatalf("second pick = %q", got)
	}
	var sent string
	bi := cmpSlashItem{kind: cmpSlashBuiltIn, id: "compact", name: "compact"}
	got, _ = a.cmpSlashPick("", bi, "/comp", 5, func(s string) bool { sent = s; return true })
	if got != "" || sent != "/compact" {
		t.Fatalf("built-in pick = %q, sent %q", got, sent)
	}
}

// An agent's command fills the composer whether or not it has a hint: codex
// lists its skills as commands, and picking one sent it at once, with no
// room for the task (X: @JcPu121734).
func TestCmpSlashAgentCommandFillsComposer(t *testing.T) {
	a := New()
	no := func(string) bool { t.Error("the command was sent"); return true }
	for _, hint := range []string{"", "what to review"} {
		it := cmpSlashItem{kind: cmpSlashACP, id: "$emoji-team", name: "$emoji-team", hint: hint}
		got, at := a.cmpSlashPick("", it, "/emo", 4, no)
		if want := "/$emoji-team "; got != want || at != len(want) {
			t.Errorf("hint %q: pick = %q %d, want %q", hint, got, at, want)
		}
		got, at = a.cmpSlashPick("", it, "please /emo the logo", 11, no)
		if want := "please /$emoji-team "; got != want+"the logo" && got != want+" the logo" || at != len(want) {
			t.Errorf("hint %q: mid-text pick = %q %d", hint, got, at)
		}
	}
}

// A prompt with a {{blank}} in it comes in with the first blank selected,
// so what is typed next fills it in (Discord: IceCodeNew: "/cleanhouse
// {{ branch name }}").
func TestCmpSlashPromptSelectsItsBlank(t *testing.T) {
	a := New()
	no := func(string) bool { t.Fatal("a prompt was sent"); return true }
	pr := cmpSlashItem{kind: cmpSlashPrompt, id: "p", name: "cleanhouse", content: "清理 {{ 分支名 }} 分支，再删掉 {{目录}}"}
	got, at := a.cmpSlashPick("", pr, "先看一下 /clean", len("先看一下 /clean"), no)
	s, e, ok := cmpPromptSlotAt(pr, got, at)
	if r := []rune(got); !ok || string(r[s:e]) != "{{ 分支名 }}" {
		t.Fatalf("%q: slot %d…%d %v", got, s, e, ok)
	}
	a.cmpPromptSlot(pr, got, at)
	if a.cmp.caret != s || a.cmp.caretEnd != e {
		t.Fatalf("selection %d…%d, want %d…%d", a.cmp.caret, a.cmp.caretEnd, s, e)
	}
	// No blank, or not a prompt: only the caret.
	for _, it := range []cmpSlashItem{{kind: cmpSlashPrompt, content: "Translate:"}, {kind: cmpSlashSkill, content: "{{x}}"}} {
		if _, _, ok := cmpPromptSlotAt(it, "Translate: {{x}} ", 17); ok {
			t.Fatalf("%+v selected a blank", it)
		}
	}
}

// A pick keeps the lines before the trigger: the newline and the
// indentation of the line it sits on stay, and the skill lands there.
func TestCmpSlashPickKeepsLines(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	a.cmp.skills = map[string]*cmpSel{}
	no := func(string) bool { t.Fatal("sent"); return true }
	skill := cmpSlashItem{kind: cmpSlashSkill, id: "s1", name: "plan-mode"}
	cases := []struct{ in, want string }{
		{"\tfoo\n\t/", "\tfoo\n\t<plan-mode> "},
		{"\tfoo\n\t/plan", "\tfoo\n\t<plan-mode> "},
		{"line one\n/plan", "line one\n<plan-mode> "},
		{"intro /plan", "intro <plan-mode> "},
		{"/plan", "<plan-mode> "},
	}
	for _, c := range cases {
		got, at := a.cmpSlashPick("t1", skill, c.in, utf8.RuneCountInString(c.in), no)
		if got != c.want || at != utf8.RuneCountInString(c.want) {
			t.Errorf("pick on %q = %q caret %d, want %q caret %d", c.in, got, at, c.want, utf8.RuneCountInString(c.want))
		}
	}
}

// Picking the same skill again removes its token and keeps the lines.
func TestCmpSlashDropSkillKeepsLines(t *testing.T) {
	a := New()
	t.Cleanup(a.Close)
	a.cmp.skills = map[string]*cmpSel{}
	no := func(string) bool { t.Fatal("sent"); return true }
	skill := cmpSlashItem{kind: cmpSlashSkill, id: "s1", name: "plan-mode"}
	for _, c := range []struct{ in, want string }{
		{"\tfoo\n\t<plan-mode> /plan", "\tfoo\n"},
		{"foo <plan-mode> /plan", "foo"},
		{"\tfoo\n\tbar <plan-mode> /plan", "\tfoo\n\tbar"},
		{"\t\tcode <plan-mode> /plan", "\t\tcode"},
		{"  spaces <plan-mode> /plan", "  spaces"},
		{"<plan-mode> after /plan", "after"},
	} {
		got, _ := a.cmpSlashPick("t1", skill, c.in, utf8.RuneCountInString(c.in), no)
		if got != c.want {
			t.Errorf("drop on %q = %q, want %q", c.in, got, c.want)
		}
	}
}
