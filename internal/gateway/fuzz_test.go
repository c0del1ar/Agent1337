package gateway

// Fuzz hardening-pass: ParseHostlist menelan teks tak terkendali dari
// model/user — tidak boleh panic/hang, dan ekspansinya terbatas.

import "testing"

func FuzzParseHostlist(f *testing.F) {
	f.Add("127.0.0.1/30, 10.0.0.1")
	f.Add("example.com")
	f.Add("10.0.0.0/8")
	f.Add("#comment\n\ninvalid!!host")
	f.Add("1.2.3.4:567")
	f.Add("")

	f.Fuzz(func(t *testing.T, data string) {
		hosts, err := ParseHostlist(data, 64)
		if err != nil {
			return
		}
		if len(hosts) > 64 {
			t.Errorf("cap dilanggar: %d host dari %q", len(hosts), data)
		}
		for _, h := range hosts {
			if h == "" {
				t.Errorf("host kosong lolos dari %q", data)
			}
		}
	})
}
