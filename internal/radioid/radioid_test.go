package radioid

import "testing"

func TestValidIdentity(t *testing.T) {
	if !ValidMAC("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa") || ValidMAC("xyz") || ValidMAC("") {
		t.Error("ValidMAC: wrong answer")
	}
	if !ValidRID("NAJJG59PI2T0K1L7L5Y8") || ValidRID("najjg59pi2") || ValidRID("") {
		t.Error("ValidRID: wrong answer")
	}
}
