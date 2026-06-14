package nasaimages

import (
	"testing"

	"github.com/tamnd/any-cli/kit"
)

// These tests are offline: they exercise the URI driver's pure string functions
// and the host wiring, which need no network. The client's HTTP behaviour is
// covered in nasaimages_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "nasaimages" {
		t.Errorf("Scheme = %q, want nasaimages", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "nasaimages" {
		t.Errorf("Identity.Binary = %q, want nasaimages", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct{ in, typ, id string }{
		{"as11-40-5931", "asset", "as11-40-5931"},
		{"PIA12345", "asset", "PIA12345"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestLocate(t *testing.T) {
	got, err := Domain{}.Locate("asset", "as11-40-5931")
	want := "https://" + Host + "/asset/as11-40-5931"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestHostWiring(t *testing.T) {
	h, err := kit.Open()
	if err != nil {
		t.Fatal(err)
	}

	got, err := h.ResolveOn("nasaimages", "as11-40-5931")
	if err != nil || got.String() != "nasaimages://asset/as11-40-5931" {
		t.Errorf("ResolveOn = (%q, %v), want nasaimages://asset/as11-40-5931", got.String(), err)
	}
}
