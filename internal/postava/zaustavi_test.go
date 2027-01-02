package postava

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Nakon zaustavljanja s nepostojećim brojem procesa u cvor.pid datoteka se
// briše kako ne bi smetala idućem zaustavljanju ili uklanjanju
func TestZaustaviBriseZaostaliPIDCvora(t *testing.T) {
	m := MjestaU(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(m.PIDCvora()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.PIDCvora(), []byte("99999999"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Zaustavi(m); err != nil {
		t.Fatalf("zaustavljanje sa zaostalim cvor.pid: %v", err)
	}
	if _, err := os.Stat(m.PIDCvora()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("zaostali cvor.pid ostao je na disku: %v", err)
	}
}

// Prepoznavanje izvršne datoteke programa radi za Windows i Unix putanje,
// bez obzira na velika slova, i odbija tuđe programe i slična imena
func TestJeProgramPutanje(t *testing.T) {
	for _, s := range []struct {
		putanja, ime string
		jest         bool
	}{
		{`C:\Users\Marko\AppData\Local\goCOP\program\gocop.exe`, "gocop.exe", true},
		{`C:\Program Files\goCOP\GOCOP.EXE`, "gocop.exe", true},
		{`gocop.exe`, "gocop.exe", true},
		{`C:\Users\Marko\AppData\Local\goCOP\postava\gocop-postava.exe`, "gocop-postava.exe", true},
		{`C:\Users\Marko\AppData\Local\goCOP\postava\gocop-postava.exe`, "gocop.exe", false},
		{`C:\Windows\System32\notepad.exe`, "gocop.exe", false},
		{`C:\Users\Marko\AppData\Local\goCOP\program\gocop.exe.bak`, "gocop.exe", false},
		{`/usr/local/bin/gocop`, "gocop", true},
		{"", "gocop.exe", false},
		{"   ", "gocop.exe", false},
	} {
		if got := jeProgramPutanje(s.putanja, s.ime); got != s.jest {
			t.Errorf("jeProgramPutanje(%q, %q) = %v, očekivano %v", s.putanja, s.ime, got, s.jest)
		}
	}
}

// Odluka o čekanju procesa: tuđi program se ne čeka, a goCOP i proces za koji
// se ne zna čiji je čekaju se
func TestCekajIzlazakPrograma(t *testing.T) {
	pozvan := false
	cekaj := func(ishod bool) func() bool {
		return func() bool {
			pozvan = true
			return ishod
		}
	}

	if !cekajIzlazakPrograma("gocop.exe", `C:\Windows\System32\notepad.exe`, nil, cekaj(false)) || pozvan {
		t.Error("zaustavljanje je čekalo na tuđi program")
	}
	if cekajIzlazakPrograma("gocop.exe", "", errors.New("pristup odbijen"), cekaj(false)) || !pozvan {
		t.Error("proces čija se putanja ne da pročitati javljen je kao ugašen, a možda je goCOP")
	}
	pozvan = false
	if !cekajIzlazakPrograma("gocop.exe", `C:\Alati\goCOP\gocop.exe`, nil, cekaj(true)) || !pozvan {
		t.Error("stvarni goCOP koji se ugasio nije dočekan")
	}
	pozvan = false
	if cekajIzlazakPrograma("gocop.exe", `C:\Alati\goCOP\GOCOP.EXE`, nil, cekaj(false)) || !pozvan {
		t.Error("stvarni goCOP koji nije izašao javljen je kao ugašen")
	}
}

// Čekanje čvora briše cvor.pid kad proces nije goCOP ili je izašao, a vraća
// grešku i čuva datoteku kad se pravi čvor nije ugasio u roku
func TestCekajCvorZaustavljanja(t *testing.T) {
	dir := t.TempDir()
	pidPut := filepath.Join(dir, "cvor.pid")

	// bez datoteke: nema što čekati
	if err := cekajCvorZaustavljanja(pidPut, time.Second, func(int, time.Duration) bool {
		t.Fatal("pozvano čekanje bez cvor.pid")
		return true
	}); err != nil {
		t.Errorf("bez cvor.pid: %v", err)
	}

	// tuđi program s istim PID-om: ne čeka se, cvor.pid se briše
	if err := os.WriteFile(pidPut, []byte("4242"), 0o644); err != nil {
		t.Fatal(err)
	}
	cekajTudji := func(pid int, _ time.Duration) bool {
		return cekajIzlazakPrograma("gocop.exe", `C:\Windows\System32\svchost.exe`, nil, func() bool {
			t.Fatalf("čekalo se na tuđi program (pid %d)", pid)
			return false
		})
	}
	if err := cekajCvorZaustavljanja(pidPut, time.Second, cekajTudji); err != nil {
		t.Fatalf("tuđi program s istim PID-om: %v", err)
	}
	if _, err := os.Stat(pidPut); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("cvor.pid za tuđi program nije obrisan: %v", err)
	}

	// pravi goCOP koji ne izlazi u roku: vraća grešku i ne briše cvor.pid
	if err := os.WriteFile(pidPut, []byte("4343"), 0o644); err != nil {
		t.Fatal(err)
	}
	cekajZapeli := func(int, time.Duration) bool {
		return cekajIzlazakPrograma("gocop.exe", `C:\Alati\goCOP\gocop.exe`, nil, func() bool { return false })
	}
	err := cekajCvorZaustavljanja(pidPut, time.Second, cekajZapeli)
	if err == nil || !strings.Contains(err.Error(), "čvor (pid 4343) se nije ugasio") {
		t.Errorf("zapeli čvor: %v", err)
	}
	if _, err := os.Stat(pidPut); err != nil {
		t.Errorf("cvor.pid obrisan iako se čvor nije ugasio: %v", err)
	}
}
