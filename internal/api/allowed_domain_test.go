package api

import (
	"net/http"
	"testing"
)

func TestAllowedDomain(t *testing.T) {
	f := newFixture(t)
	admin := f.login(adminUser, adminPW)
	owner := f.register("owner", "password1")
	f.register("other", "password2")
	token, other := f.login("owner", "password1"), f.login("other", "password2")
	rd := f.createRadio(admin, mac1, rid1, &owner.Id)
	path := "/api/radios/" + itoa(rd.Id) + "/allowed-domain"

	get := func() *string {
		t.Helper()
		rec := f.do("GET", path, token, nil)
		f.expect(rec, http.StatusOK)
		return decode[AllowedDomain](t, rec).AllowedDomain
	}
	if got := get(); got != nil {
		t.Errorf("new radio: %q, want null", *got)
	}

	rec := f.do("PUT", path, token, AllowedDomainInput{AllowedDomain: "Home.example,192.0.2.7"})
	f.expect(rec, http.StatusOK)
	const want = "home.example, 192.0.2.7"
	if got := decode[AllowedDomain](t, rec).AllowedDomain; got == nil || *got != want {
		t.Errorf("answer = %v, want %q", got, want)
	}

	// wrong input changes nothing; {} must not remove the limit
	f.expect(f.do("PUT", path, token, AllowedDomainInput{AllowedDomain: "192.0.2.300"}), http.StatusBadRequest)
	f.expect(f.do("PUT", path, token, map[string]any{}), http.StatusBadRequest)
	f.expect(f.do("PUT", path, token, map[string]any{"allowed_domain": nil}), http.StatusBadRequest)

	// only the owner and admins
	for method, body := range map[string]any{"GET": nil, "PUT": AllowedDomainInput{AllowedDomain: "all"}, "DELETE": nil} {
		f.expect(f.do(method, path, "", body), http.StatusUnauthorized)
		f.expect(f.do(method, path, other, body), http.StatusNotFound)
	}
	f.expect(f.do("GET", path, admin, nil), http.StatusOK)
	if got := get(); got == nil || *got != want {
		t.Errorf("after refused changes: %v, want %q", got, want)
	}

	// the JSON API and the utilities of the radio do not use the list: the test client is not in it
	f.expect(f.do("GET", "/api/radios/"+itoa(rd.Id)+"/radio", token, nil), http.StatusOK)

	f.expect(f.do("DELETE", path, token, nil), http.StatusNoContent)
	if got := get(); got != nil {
		t.Errorf("after delete: %q, want null", *got)
	}
}

func TestMyIP(t *testing.T) {
	f := newFixture(t)
	f.expect(f.do("GET", "/api/me/ip", "", nil), http.StatusUnauthorized)
	rec := f.do("GET", "/api/me/ip", f.login(adminUser, adminPW), nil)
	f.expect(rec, http.StatusOK)
	// the address of httptest.NewRequest
	if got := decode[ClientIp](t, rec).Ip; got == nil || *got != "192.0.2.1" {
		t.Errorf("ip = %v, want 192.0.2.1", got)
	}
}
