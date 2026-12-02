package potrosnja

import (
	"context"
	"math"
	"runtime"
	"testing"
	"time"
)

func blizu(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestUdioProcesoraIzDvaUzorka(t *testing.T) {
	cases := []struct {
		ime            string
		prije, poslije time.Duration
		proteklo       time.Duration
		jezgri         int
		want           float64
	}{
		{"pola jedne od dvije jezgre", 10 * time.Second, 17500 * time.Millisecond, 15 * time.Second, 2, 0.25},
		{"sve četiri jezgre", 0, 60 * time.Second, 15 * time.Second, 4, 1},
		{"više od svih jezgri se reže", 0, 90 * time.Second, 15 * time.Second, 4, 1},
		{"bez proteklog vremena", 0, time.Second, 0, 4, 0},
		{"brojilo se vratilo", 5 * time.Second, time.Second, 15 * time.Second, 1, 0},
		{"bez jezgri", 0, time.Second, 15 * time.Second, 0, 0},
	}
	for _, c := range cases {
		if got := Udio(c.prije, c.poslije, c.proteklo, c.jezgri); !blizu(got, c.want) {
			t.Errorf("%s: udio %v, želim %v", c.ime, got, c.want)
		}
	}
}

func TestStupciDrzeZadnjihDesetMinuta(t *testing.T) {
	u := &Uzorkivac{}
	pocetak := time.Date(2026, 12, 2, 14, 30, 0, 0, time.UTC)
	procesor := time.Duration(0)
	for i := 0; i <= BrojStupaca+5; i++ {
		sad := pocetak.Add(time.Duration(i) * RazmakStupca)
		u.Zabiljezi(sad, procesor, 2, i == BrojStupaca+5)
		procesor += 3 * time.Second // 3 s u 15 s na dvije jezgre = 10 %
	}
	s := u.Stupci()
	if len(s) != BrojStupaca {
		t.Fatalf("%d stupaca, želim %d", len(s), BrojStupaca)
	}
	if want := pocetak.Add(time.Duration(BrojStupaca+5) * RazmakStupca); !s[len(s)-1].Kraj.Equal(want) {
		t.Fatalf("zadnji stupac završava %v, želim %v", s[len(s)-1].Kraj, want)
	}
	if !blizu(s[0].Udio, 0.1) || !s[len(s)-1].SatniKrug || s[0].SatniKrug {
		t.Fatalf("stupci %+v … %+v", s[0], s[len(s)-1])
	}
}

func TestPrviUzorakNemaStupca(t *testing.T) {
	u := &Uzorkivac{}
	u.Zabiljezi(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), time.Second, 4, false)
	if len(u.Stupci()) != 0 {
		t.Fatal("jedan uzorak ne može dati udio")
	}
}

func TestProsjekZadnjeMinute(t *testing.T) {
	u := &Uzorkivac{}
	sad := time.Date(2026, 12, 2, 14, 45, 0, 0, time.UTC)
	if _, ok := u.ProsjekZadnjeMinute(sad, 0, 1); ok {
		t.Fatal("bez uzorka nema prosjeka")
	}
	// uzorci prije 90, 75, 60, 45 … 0 s; prije minutu potrošeno 30 s
	for i := 6; i >= 0; i-- {
		u.Zabiljezi(sad.Add(-time.Duration(i)*RazmakStupca), time.Duration(6-i)*10*time.Second, 1, false)
	}
	// od uzorka prije 60 s (20 s potrošeno) do sada (35 s) na jednoj jezgri
	got, ok := u.ProsjekZadnjeMinute(sad.Add(5*time.Second), 35*time.Second, 1)
	if !ok || !blizu(got, 15.0/65.0) {
		t.Fatalf("prosjek %v (%v), želim %v", got, ok, 15.0/65.0)
	}

	// program radi kraće od minute: od najstarijeg uzorka
	k := &Uzorkivac{}
	k.Zabiljezi(sad, 0, 2, false)
	got, ok = k.ProsjekZadnjeMinute(sad.Add(20*time.Second), 10*time.Second, 2)
	if !ok || !blizu(got, 0.25) {
		t.Fatalf("kratko: prosjek %v (%v)", got, ok)
	}
	if _, ok := k.ProsjekZadnjeMinute(sad.Add(500*time.Millisecond), time.Second, 2); ok {
		t.Fatal("pola sekunde nije dovoljno za prosjek")
	}
}

func TestStupacZnaDaJeRadioSatniKrug(t *testing.T) {
	e := novaEvidencija(time.Now)
	u := &Uzorkivac{}
	if u.satniKrugRadio(e) {
		t.Fatal("krug se nije pokrenuo")
	}
	// krug je počeo i završio između dva uzorka
	e.pod(context.Background(), context.Background(), SatniKrug, func(context.Context) {})
	if !u.satniKrugRadio(e) {
		t.Fatal("kratki krug između uzoraka nije zabilježen")
	}
	if u.satniKrugRadio(e) {
		t.Fatal("isti krug zabilježen dvaput")
	}
	e.pod(context.Background(), context.Background(), SatniKrugRucno, func(context.Context) {
		if !u.satniKrugRadio(e) {
			t.Error("ručni krug koji radi nije zabilježen")
		}
		if !u.satniKrugRadio(e) {
			t.Error("krug koji još radi mora se vidjeti i u idućem stupcu")
		}
	})
	e.pod(context.Background(), context.Background(), "nadzor diska", func(context.Context) {})
	if u.satniKrugRadio(e) {
		t.Fatal("drugi posao nije satni krug")
	}
}

func TestMemorijaPoDijelovima(t *testing.T) {
	const mb = 1 << 20
	m := slozMemoriju(map[string]uint64{
		mjObjekti: 142 * mb, mjSlobodno: 50 * mb, mjNeiskoristo: 11 * mb, mjStogovi: 8 * mb, mjStogoviOS: 1 * mb,
		mjUkupno: 300 * mb, mjVraceno: 54 * mb, mjCilj: 284 * mb, mjGorutine: 214,
	}, map[string]float64{mjProcCiscenje: 1.8, mjProcUkupno: 100})
	want := MemorijaPrograma{Podaci: 142 * mb, Rezerva: 61 * mb, Zadaci: 9 * mb, OstaloGo: 34 * mb, UkupnoGo: 246 * mb,
		CiljCiscenja: 284 * mb, Gorutina: 214}
	if !blizu(m.UdioCiscenja, 0.018) {
		t.Fatalf("udio čišćenja %v", m.UdioCiscenja)
	}
	if m.UdioCiscenja = 0; m != want {
		t.Fatalf("memorija %+v\nželim %+v", m, want)
	}
	if prazno := slozMemoriju(map[string]uint64{}, map[string]float64{}); prazno != (MemorijaPrograma{}) {
		t.Fatalf("bez brojki %+v", prazno)
	}
}

func TestMemorijaIzRuntimea(t *testing.T) {
	m := Memorija()
	if m.Podaci == 0 || m.UkupnoGo < m.Podaci || m.Gorutina == 0 || m.CiljCiscenja == 0 {
		t.Fatalf("runtime nije dao brojke: %+v", m)
	}
}

func TestProcesOdSustava(t *testing.T) {
	p := ProcesSada()
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
		if !p.ZnaProcesor || !p.ZnaMemoriju || p.Memorija == 0 {
			t.Fatalf("sustav %s nije javio proces: %+v", runtime.GOOS, p)
		}
		if p.MemorijaNajvise != (runtime.GOOS == "darwin") {
			t.Fatalf("najviše od pokretanja samo na macOS-u: %+v", p)
		}
	}
}

func TestUzorkivacBiljeziOdmah(t *testing.T) {
	if !ProcesSada().ZnaProcesor {
		t.Skip("sustav ne javlja procesorsko vrijeme")
	}
	ctx, otkazi := context.WithCancel(context.Background())
	gotovo := make(chan struct{})
	go func() { defer close(gotovo); Uzorkuj(ctx) }()
	for range 200 {
		zadaniUzorkivac.mu.Lock()
		n := len(zadaniUzorkivac.uzorci)
		zadaniUzorkivac.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	otkazi()
	<-gotovo
	if _, ok := ProcesorZadnjeMinute(ProcesSada(), time.Now().Add(2*time.Second)); !ok {
		t.Fatal("nakon prvog uzorka nema prosjeka")
	}
	if _, ok := ProcesorZadnjeMinute(Proces{}, time.Now()); ok {
		t.Fatal("bez procesorskog vremena nema prosjeka")
	}
}

func TestPokrenutIStupciProgramaPrijeUzorka(t *testing.T) {
	if p := Pokrenut(); p.IsZero() || p.After(time.Now()) {
		t.Fatalf("pokrenut %v", p)
	}
	if n := len(StupciProcesora()); n > BrojStupaca {
		t.Fatalf("%d stupaca", n)
	}
}
