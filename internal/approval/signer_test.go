package approval

import "testing"

func TestPublicHost(t *testing.T) {
	for _, host := range []string{"", "localhost", "foo.local", "metadata.google.internal", "127.0.0.1", "::ffff:127.0.0.1", "169.254.169.254", "168.63.129.16", "192.168.0.1", "100.64.1.1", "::1", "fc00::1", "2001:db8::1", "https://example.org", "target.example:80"} {
		if PublicHost(host) {
			t.Errorf("accepted %q", host)
		}
	}
	for _, host := range []string{"target.example", "1.1.1.1", "2606:4700:4700::1111"} {
		if !PublicHost(host) {
			t.Errorf("rejected %q", host)
		}
	}
}
