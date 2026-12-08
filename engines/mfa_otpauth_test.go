package engines

import (
	"strings"
	"testing"
)

// 475.1: the authenticator entry reads "Wholeops ERP". A space in the issuer
// goes out as %20 in both the label and the issuer parameter, never "+",
// which some authenticator apps show as typed; other characters stay escaped.
func TestOTPAuthURLIssuerSpace(t *testing.T) {
	got := BuildOTPAuthURL("JBSWY3DPEHPK3PXP", "manager1", "Wholeops ERP")
	want := "otpauth://totp/Wholeops%20ERP:manager1?secret=JBSWY3DPEHPK3PXP&issuer=Wholeops%20ERP&"
	if !strings.HasPrefix(got, want) {
		t.Fatalf("otpauth URL:\n got %s\nwant prefix %s", got, want)
	}
	if strings.Contains(got, "+") {
		t.Fatalf("a space must not go out as +: %s", got)
	}
	if got := BuildOTPAuthURL("S", "a", "A&B=C"); !strings.Contains(got, "&issuer=A%26B%3DC&") {
		t.Fatalf("issuer must stay query-escaped: %s", got)
	}
}
