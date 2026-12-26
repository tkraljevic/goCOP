package javnivodostaji

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gocop/internal/hidroview"
)

// Adresa letve je poveznica na postaju u njihovu sučelju; iz nje se mora
// pročitati šifra postaje, a tuđe adrese ne smiju završiti kod ovog čitača.
func TestHidroViewPrepoznajeSvojeAdrese(t *testing.T) {
	const site = "5QpcTwBap96QWw7puV8xCFipnPXWN7KenjoaLBFb1WCF"
	h := &HidroView{}
	for _, a := range []string{
		AdresaHidroView(site),
		"https://hdv.voda.hr/#/site/" + site,
		"https://hdv.voda.hr/api/v1/installed_equipment/get?site_id=" + site,
	} {
		if PostajaHidroViewIzAdrese(a) != site {
			t.Errorf("iz %q ne čita se šifra postaje", a)
		}
		if !h.Prepoznaje(a) {
			t.Errorf("čitač ne prepoznaje svoju adresu %q", a)
		}
	}
	for _, tudja := range []string{
		AdresaPostaje(Postaja{ID: 425, Sektor: 2}),
		AdresaHidmet(42010),
		AdresaSHMU(5140),
		"https://hdv.voda.hr/", // bez šifre postaje
	} {
		if h.Prepoznaje(tudja) {
			t.Errorf("čitač prepoznaje tuđu adresu %q", tudja)
		}
	}
}

// Bez upisanog računa letva mora jasno reći što nedostaje, a ne šutjeti.
func TestHidroViewBezRacunaJavljaSto(t *testing.T) {
	h := &HidroView{}
	_, err := h.Ocitanja(t.Context(), AdresaHidroView("5QpcTwBap96QWw7puV8xCFipnPXWN7Kenjoa"))
	if err == nil {
		t.Fatal("bez računa mora javiti grešku")
	}
	if got := err.Error(); got == "" {
		t.Error("greška nema poruku")
	}
}

// Tlačni zapisivač javlja samo promjenu, pa puni sat često nema svoju
// vrijednost. Tada vrijedi zadnja javljena — ali ne dovijeka: nakon šest sati
// šutnje sat ostaje prazan, da se prekid dojave ne pretvori u ravnu crtu.
func TestPuniSatiDrziZadnjuJavljenu(t *testing.T) {
	t0 := time.Date(2000, 1, 3, 8, 0, 0, 0, time.UTC)
	u := func(min int) time.Time { return t0.Add(time.Duration(min) * time.Minute) }
	v := []hidroview.Vrijednost{
		{Kad: u(75), Vrijednost: 1.00},  // 09:15
		{Kad: u(150), Vrijednost: 1.20}, // 10:30
		{Kad: u(360), Vrijednost: 0.90}, // 14:00, točno na sat
		{Kad: u(902), Vrijednost: 0.50}, // 23:02, unutar pet minuta
	}
	got := puniSati(v, u(30), u(930)) // 08:30 … 23:30
	zelim := map[int]float64{
		10: 1.00, 11: 1.20, 12: 1.20, 13: 1.20, // zadržano
		14: 0.90, 15: 0.90, 16: 0.90, 17: 0.90, 18: 0.90, 19: 0.90, 20: 0.90, // 20:00 je točno šest sati
		23: 0.50,
	}
	for sat := 8; sat <= 23; sat++ {
		kad := time.Date(2000, 1, 3, sat, 0, 0, 0, time.UTC).Unix()
		v, ima := got[kad]
		z, treba := zelim[sat]
		switch {
		case treba && !ima:
			t.Errorf("%02d:00 nema vrijednosti, očekivano %.2f", sat, z)
		case !treba && ima:
			t.Errorf("%02d:00 ima %.2f, a sat mora ostati prazan", sat, v)
		case treba && v != z:
			t.Errorf("%02d:00 = %.2f, očekivano %.2f", sat, v, z)
		}
	}
	if len(puniSati(nil, u(0), u(60))) != 0 {
		t.Error("bez vrijednosti mora vratiti prazno")
	}
}

// Kad se sustav ne da dosegnuti, druga letva istog sustava ne čeka nego
// odmah dobije odgovor da je sustav nedostupan; kriva lozinka to ne radi.
func TestHidroViewOsiguracNakonMrezneGreske(t *testing.T) {
	// zatvorena vrata: veza se odbija odmah
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	adresa := "http://" + l.Addr().String()
	l.Close()
	h := &HidroView{Base: adresa, Racun: func(string) (string, string, bool) { return "k", "l", true }}
	ctx := context.Background()
	_, err = h.Ocitanja(ctx, "https://hdv.voda.hr/#/site/AAAAAAAAAAAAAAAAAAAA/latest")
	if err == nil || strings.Contains(err.Error(), "nedostupan od") {
		t.Fatalf("prva letva: %v", err)
	}
	_, err = h.Ocitanja(ctx, "https://hdv.voda.hr/#/site/BBBBBBBBBBBBBBBBBBBB/latest")
	if err == nil || !strings.Contains(err.Error(), "nedostupan od") {
		t.Fatalf("druga letva mora dobiti osigurač: %v", err)
	}
	// istekao predah: pokušava iznova
	for k := range h.nedostupan {
		h.nedostupan[k] = time.Now().Add(-Predah - time.Second)
	}
	_, err = h.Ocitanja(ctx, "https://hdv.voda.hr/#/site/BBBBBBBBBBBBBBBBBBBB/latest")
	if err == nil || strings.Contains(err.Error(), "nedostupan od") {
		t.Fatalf("nakon predaha opet se pokušava: %v", err)
	}
}

// Krug u 13:02: radarski zapisivač javlja svakih petnaest minuta, a zadnje
// je javio u 12:45. Sat 13 h tada ostaje prazan, jer zapisivač do 13:05 još
// može javiti, a upisan sat se više ne mijenja; vrijednost iz 12:45 sat
// dobije tek kad prozor prođe. Vrijednost javljena oko punog sata vrijedi
// odmah.
func TestPuniSatiNeDrziDokProzorTraje(t *testing.T) {
	sat := time.Date(2000, 1, 3, 13, 0, 0, 0, time.UTC)
	u := func(min int) time.Time { return sat.Add(time.Duration(min) * time.Minute) }
	do1245 := []hidroview.Vrijednost{{Kad: u(-30), Vrijednost: 1.10}, {Kad: u(-15), Vrijednost: 1.12}}
	if v, ima := puniSati(do1245, u(-60), u(2))[sat.Unix()]; ima {
		t.Errorf("u 13:02 sat 13 h ima %.2f iz 12:45, a prozor još traje", v)
	}
	if v := puniSati(do1245, u(-60), u(5))[sat.Unix()]; v != 1.12 {
		t.Errorf("u 13:05 sat 13 h ima %.2f, želim 1.12 iz 12:45", v)
	}
	naSat := append(do1245, hidroview.Vrijednost{Kad: u(0), Vrijednost: 1.15})
	if v := puniSati(naSat, u(-60), u(2))[sat.Unix()]; v != 1.15 {
		t.Errorf("u 13:02 sat 13 h ima %.2f, želim 1.15 javljeno u 13:00", v)
	}
}

func laziHidroView(t *testing.T, pada map[string]bool) *httptest.Server {
	t.Helper()
	kljuc, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(&kljuc.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	sat := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour).Unix()

	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/login/get_rsa_key":
			if err := json.NewEncoder(w).Encode(map[string]string{"rsa_key": pubPEM}); err != nil {
				t.Error(err)
			}
		case "/api/v1/login/get_token":
			if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok", "token": "probni-token"}); err != nil {
				t.Error(err)
			}
		case "/api/v1/installed_equipment/get":
			w.Write([]byte(`{"status":"ok","installed_equipment":{` +
				`"postprocessing":[{"msr_id":"msr-vodostaj","qty_id":"#hydro-$7","description":"srednji"}],` +
				`"instruments":[{"name":"sonda","measurements":[` +
				`{"msr_id":"msr-temp","qty_id":"#hydro-$18"},` +
				`{"msr_id":"msr-protok","qty_id":"#hydro--$$$$25"}` +
				`]}]}}`))
		case "/api/v1/data/get":
			id := r.URL.Query().Get("id0")
			if pada[id] {
				http.Error(w, "privremena greška", http.StatusInternalServerError)
				return
			}
			switch id {
			case "msr-vodostaj":
				fmt.Fprintf(w, "timestamp,value\n%d,1.45\n", sat)
			case "msr-temp":
				fmt.Fprintf(w, "timestamp,value\n%d,11.5\n", sat)
			case "msr-protok":
				fmt.Fprintf(w, "timestamp,value\n%d,82.4\n", sat)
			default:
				http.NotFound(w, r)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// Kad na HydroViewu upit za vodostaj uspije, a dodatni upit za temperaturu ili
// protok ne uspije, pročitani vodostaj se ipak vraća, a greška dodatnog upita
// zapisuje se u zapisnik programa. Neuspjeh samog upita za vodostaj i dalje
// vraća grešku.
func TestHidroViewVracaVodostajKadDodatniUpitPadne(t *testing.T) {
	const site = "5QpcTwBap96QWw7puV8xCFipnPXWN7KenjoaLBFb1WCF"
	adresa := AdresaHidroView(site)
	novi := func(base string) *HidroView {
		return &HidroView{Base: base, Sati: 6, Racun: func(string) (string, string, bool) { return "pero", "tajna", true }}
	}

	var zapisnik bytes.Buffer
	stari := log.Writer()
	log.SetOutput(&zapisnik)
	t.Cleanup(func() { log.SetOutput(stari) })

	// 1. temperatura i protok padaju -> vodostaj se ipak vraća, greške u zapisniku
	s := laziHidroView(t, map[string]bool{"msr-temp": true, "msr-protok": true})
	redci, err := novi(s.URL).Ocitanja(context.Background(), adresa)
	if err != nil {
		t.Fatalf("očekivan vodostaj bez greške, dobivena greška: %v", err)
	}
	if len(redci) == 0 || redci[0].LevelCm == nil || *redci[0].LevelCm != 145 {
		t.Fatalf("neočekivani redci vodostaja: %+v", redci)
	}
	if redci[0].TempC != nil || redci[0].FlowM3s != nil {
		t.Errorf("temperatura i protok moraju biti prazni: %+v", redci[0])
	}
	if got := zapisnik.String(); !strings.Contains(got, "temperatura") || !strings.Contains(got, "protok") {
		t.Errorf("greške dodatnih upita nisu zapisane u zapisnik: %q", got)
	}

	// 2. kad padne samo protok, vraćaju se i vodostaj i temperatura
	s2 := laziHidroView(t, map[string]bool{"msr-protok": true})
	redci2, err := novi(s2.URL).Ocitanja(context.Background(), adresa)
	if err != nil || len(redci2) == 0 || redci2[0].LevelCm == nil || *redci2[0].LevelCm != 145 || redci2[0].TempC == nil || *redci2[0].TempC != 11.5 || redci2[0].FlowM3s != nil {
		t.Fatalf("vodostaj + temperatura bez protoka: %+v %v", redci2, err)
	}

	// 2b. kad padne samo temperatura, vraćaju se i vodostaj i protok
	s2b := laziHidroView(t, map[string]bool{"msr-temp": true})
	redci2b, err := novi(s2b.URL).Ocitanja(context.Background(), adresa)
	if err != nil || len(redci2b) == 0 || redci2b[0].LevelCm == nil || *redci2b[0].LevelCm != 145 || redci2b[0].TempC != nil || redci2b[0].FlowM3s == nil || *redci2b[0].FlowM3s != 82.4 {
		t.Fatalf("vodostaj + protok bez temperature: %+v %v", redci2b, err)
	}

	// 3. kad padne sam upit za vodostaj, vraća se greška kao i dosad
	s3 := laziHidroView(t, map[string]bool{"msr-vodostaj": true})
	if _, err := novi(s3.URL).Ocitanja(context.Background(), adresa); err == nil {
		t.Error("neuspjeh upita za vodostaj mora vratiti grešku")
	}
}
