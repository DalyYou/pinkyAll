package policy

import (
	"testing"

	"github.com/DIYgod/pinky/internal/screen"
)

var (
	safari    = screen.App{Name: "Safari", ID: "com.apple.mobilesafari"}
	filmPrice = text("$39 for one film", 600)
)

// TestSignOutIsNoPayment: signing out moves no money, whatever prices the
// page shows (GitHub issue #409: "Pay: “Sign out”?" in Safari). It stays a
// commit, which the person's rules for commits judge.
func TestSignOutIsNoPayment(t *testing.T) {
	for _, l := range []string{"Sign out", "Sign Out", "Log out", "Logout", "SIGN OUT →", "Se déconnecter", "Cerrar sesión",
		"Esci dall’account", "Выйти из аккаунта", "退出登录", "登出", "ログアウト", "ログアウトする", "로그아웃", "로그아웃하기"} {
		for _, role := range []string{screen.RoleButton, screen.RoleLink} {
			in := tapOn(safari, screen.Element{Ref: 1, Role: role, Label: l}, filmPrice)
			if v := Default().Evaluate(in); v.Decision != Allow || !v.Has(Commit) || v.Has(Payment) {
				t.Errorf("%s %q by default: %v %q (kinds %v), want a commit that is no payment", role, l, v.Decision, v.Rule, v.Kinds)
			}
			if v := commitsEngine(t).Evaluate(in); v.Decision != Ask || v.Rule != "Commits" || v.Has(Payment) {
				t.Errorf("%s %q with preset 1: %v %q (kinds %v), want the commits rule", role, l, v.Decision, v.Rule, v.Kinds)
			}
		}
	}
}

// TestSignOutStaysPayment: a label that says more than signing out, an
// icon, a dialog's OK and any other commit stay payments beside a price.
func TestSignOutStaysPayment(t *testing.T) {
	for _, l := range []string{"Sign out and pay", "Sign out $5", "Log out, buy later", "Sign off", "退出登录并支付", "退出登录 ¥5",
		"注销", "确认退出登录", "Delete", "Submit", "Confirm"} {
		if v := Default().Evaluate(tapOn(safari, screen.Element{Ref: 1, Role: screen.RoleButton, Label: l}, filmPrice)); v.Decision != Ask || !v.Has(Payment) {
			t.Errorf("%q: %v %q (kinds %v), want a payment", l, v.Decision, v.Rule, v.Kinds)
		}
	}
	icon := screen.Element{Ref: 1, Role: screen.RoleButton, ID: "logout_button"}
	if v := Default().Evaluate(tapOn(safari, icon, filmPrice)); !v.Has(Payment) {
		t.Errorf("icon: %v (kinds %v), want a payment", v.Decision, v.Kinds)
	}
	// Text only OCR read may hold two buttons.
	both := screen.Element{Ref: 1, Role: screen.RoleText, Source: screen.SourceOCR, Label: "Sign out  Pay"}
	if isSignOutLabel(both.Label) {
		t.Error("two buttons read as one are a sign-out label")
	}
}
