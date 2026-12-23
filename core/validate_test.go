package core

import (
	"strings"
	"testing"
)

func TestTextValidate(t *testing.T) {
	if err := TextValidate("valid"); err != nil {
		t.Errorf("Expected valid text to pass, got error: %s", err)
	}
	if err := TextValidate("  "); err == nil {
		t.Errorf("Expected spaces to fail")
	}
	if err := TextValidate("two words"); err == nil {
		t.Errorf("Expected multiple words to fail")
	}
	// Security validations
	invalidTexts := []string{
		"user'name",
		"user\"name",
		"user\\name",
		"user$name",
		"user`name",
		"user\tname",
		"user\nname",
		"user\rname",
	}
	for _, it := range invalidTexts {
		if err := TextValidate(it); err == nil {
			t.Errorf("Expected invalid text %q to fail validation, but it passed", it)
		}
	}
}

func TestEmailValidate(t *testing.T) {
	validEmails := []string{
		"test@example.com",
		"user.name+alias@mail.example.com",
		"123@example.org",
	}
	for _, email := range validEmails {
		if err := EmailValidate(email); err != nil {
			t.Errorf("Expected email %q to pass, got error: %s", email, err)
		}
	}

	invalidEmails := []string{
		"invalidemail",
		"@example.com",
		"user@",
		"user@domain",
		"user'name@example.com",
		"user$name@example.com",
		"user\tname@example.com",
		"user\nname@example.com",
	}
	for _, email := range invalidEmails {
		if err := EmailValidate(email); err == nil {
			t.Errorf("Expected email %q to fail validation, but it passed", email)
		}
	}
}

func TestAddressValidate(t *testing.T) {
	if err := AddressValidate("http://localhost"); err != nil {
		t.Errorf("Expected http://localhost to pass, got error: %s", err)
	}
	if err := AddressValidate("https://chemotion.example.com:8080"); err != nil {
		t.Errorf("Expected https://chemotion.example.com:8080 to pass, got error: %s", err)
	}
	if err := AddressValidate("ftp://invalid"); err == nil {
		t.Errorf("Expected invalid protocol to fail")
	}
	if err := AddressValidate("http://invalid:abc"); err == nil {
		t.Errorf("Expected invalid port to fail")
	}
	for _, port := range []string{"1", "443", "65535"} {
		if err := AddressValidate("http://localhost:" + port); err != nil {
			t.Errorf("port %s refused: %v", port, err)
		}
	}
	for _, port := range []string{"0", "-1", "65536", "99999"} {
		err := AddressValidate("http://localhost:" + port)
		if err == nil {
			t.Errorf("port %s accepted", port)
		} else if err.Error() != "port must be an integer from 1 to 65535" {
			t.Errorf("port %s: error %q", port, err)
		}
	}
}

func TestSplitAddress(t *testing.T) {
	proto, domain, port := SplitAddress("http://localhost:4000")
	if proto != "http" || domain != "localhost" || port != 4000 {
		t.Errorf("Expected http, localhost, 4000; got %s, %s, %d", proto, domain, port)
	}

	proto2, domain2, port2 := SplitAddress("https://chemotion.org")
	if proto2 != "https" || domain2 != "chemotion.org" || port2 != 0 {
		t.Errorf("Expected https, chemotion.org, 0; got %s, %s, %d", proto2, domain2, port2)
	}
}

func TestInstanceValidate(t *testing.T) {
	origConf := Conf
	defer func() { Conf = origConf }()

	Conf = NewSafeViper()
	Conf.Set(JoinKey(InstancesWord, "myinst", "name"), "myinst")

	if err := InstanceValidate("myinst"); err != nil {
		t.Errorf("Expected myinst to be valid, got: %v", err)
	}
	if err := InstanceValidate("unknown"); err == nil {
		t.Errorf("Expected unknown instance to be invalid")
	}

	// an instance whose creation still runs is in the configuration but is
	// not one yet
	done := MarkInstanceCreating("myinst")
	err := InstanceValidate("myinst")
	if err == nil || !strings.Contains(err.Error(), "still being created") {
		t.Errorf("an instance being created passed: %v", err)
	}
	done()
	if err := InstanceValidate("myinst"); err != nil {
		t.Errorf("the instance is refused after its creation: %v", err)
	}
}

// A name part that comes from outside can't leave the folder it is meant for.
func TestNamePartValidate(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "../x", "a/b", `a\b`, "a:b", "a\x00b", ".recover"} {
		if NamePartValidate(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"main", "main-1a2b3c4d", "lab_2", "x.y"} {
		if err := NamePartValidate(good); err != nil {
			t.Errorf("%q refused: %v", good, err)
		}
	}
}

func TestAddressValidateRefusesBadHosts(t *testing.T) {
	for _, bad := range []string{
		"http://eln.example.org;rm -rf", "https://a b.example.org", "http://x`id`.org",
		"http://host$(x):4000", "http://-bad.example.org", "https://a..b", "http://[::1:4000",
		"http://eln.example.org\\evil", "http://user@host.org",
	} {
		if AddressValidate(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{
		"http://localhost:4000", "https://eln.example.org", "https://eln.example.org/", "http://10.0.0.5:8080", "http://[::1]:4000", "https://[2001:db8::1]",
	} {
		if err := AddressValidate(good); err != nil {
			t.Errorf("%q refused: %v", good, err)
		}
	}
}

// An address is scheme, host and an optional port: no path (a trailing / is
// fine), and an IPv6 address in one pair of brackets.
func TestAddressValidateHostAndPortOnly(t *testing.T) {
	for _, good := range []string{"http://localhost/", "https://eln.example.org/", "http://[::1]:4000", "https://[2001:db8::1]"} {
		if err := AddressValidate(good); err != nil {
			t.Errorf("%q refused: %v", good, err)
		}
	}
	for _, bad := range []string{"http://host/../../evil", "https://eln.example.org/chemotion", "http://[[::1]]", "http://[[::1]]:4000", "http://[127.0.0.1]", "http://localhost:4000/x"} {
		if AddressValidate(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// SplitAddress takes an IPv6 address apart at the port, not at its colons.
func TestSplitAddressIPv6(t *testing.T) {
	proto, host, port := SplitAddress("http://[::1]:4000")
	if proto != "http" || host != "[::1]" || port != 4000 {
		t.Errorf("got %s, %s, %d", proto, host, port)
	}
	if _, host, port := SplitAddress("https://[2001:db8::1]"); host != "[2001:db8::1]" || port != 0 {
		t.Errorf("without a port: %s, %d", host, port)
	}
	if _, host, port := SplitAddress("https://eln.example.org/"); host != "eln.example.org" || port != 0 {
		t.Errorf("a trailing slash: %s, %d", host, port)
	}
}
