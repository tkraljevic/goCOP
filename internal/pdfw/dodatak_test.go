package pdfw

import (
	"bytes"
	"testing"
	"time"
)

// Potpis koji sam završava nulom ne smije se skratiti. Mjesto za potpis je
// popunjeno nulama, pa se rep mora odrezati po duljini iz DER zaglavlja, a
// ne brisanjem nula s kraja — inače bi otprilike svaki stoti potpis postao
// nečitljiv.
func TestPotpisKojiZavrsavaNulomSeNeSkracuje(t *testing.T) {
	sadrzaj := make([]byte, 300)
	for i := range sadrzaj {
		sadrzaj[i] = byte(i)
	}
	sadrzaj[len(sadrzaj)-1] = 0 // zapis zakonito završava nulom
	zapis := append([]byte{0x30, 0x82, byte(len(sadrzaj) >> 8), byte(len(sadrzaj))}, sadrzaj...)
	dopunjen := append(append([]byte{}, zapis...), make([]byte, 7800)...)
	if got := bezDopune(dopunjen); len(got) != len(zapis) || got[len(got)-1] != 0 {
		t.Errorf("duljina %d, očekivano %d", len(got), len(zapis))
	}
	// kratki oblik duljine i zapis bez dopune
	kratki := append([]byte{0x30, 0x03}, 1, 2, 0)
	if got := bezDopune(append(append([]byte{}, kratki...), 0, 0, 0)); len(got) != 5 {
		t.Errorf("kratki oblik: %d bajtova", len(got))
	}
	if got := bezDopune(kratki); len(got) != 5 {
		t.Errorf("bez dopune: %d bajtova", len(got))
	}
	// smeće se ne da pročitati, pa ostaje staro ponašanje
	if got := bezDopune([]byte{0x30, 0x80, 1, 2, 0, 0}); len(got) != 4 {
		t.Errorf("neodređena duljina: %d bajtova", len(got))
	}
}

// Razlog potpisa u PDF-u stoji kao UTF-16; traži se točno taj tekst
func TestImaRazlog(t *testing.T) {
	pdf := []byte("%PDF-1.4 /Reason " + tekstUTF16("Predaja dnevnog lista č 12") + " kraj")
	for razlog, zeli := range map[string]bool{
		"Predaja dnevnog lista č 12": true,
		"Predaja dnevnog lista":      true, // početak razloga; broj lista slijedi
		"Ovjera dnevnog lista č 12":  false,
	} {
		if got := ImaRazlog(pdf, razlog); got != zeli {
			t.Errorf("%q: %v", razlog, got)
		}
	}
}

// Oštećen raspon u PDF-u (golemi ili negativni brojevi) ne smije srušiti
// čitanje potpisa: takav se potpis preskoči, a ostali se i dalje čitaju.
func TestPotpisiPreskacuOstecenRaspon(t *testing.T) {
	pdf := dokumentZaDodatak(t)
	prvi := &lazniPotpisnik{cms: cmsZapis(100)}
	v1, err := Dodaj(pdf, Dodatak{Stranica: 1, Potpisnik: prvi.potpisi, Ime: "Marko Markić", Kad: kadDodatka})
	if err != nil {
		t.Fatal(err)
	}
	drugi := &lazniPotpisnik{cms: cmsZapis(120)}
	v2, err := Dodaj(v1, Dodatak{Stranica: 1, Potpisnik: drugi.potpisi, Ime: "Ana Anić", Kad: kadDodatka})
	if err != nil {
		t.Fatal(err)
	}
	i := bytes.Index(v2, []byte("/ByteRange ["))
	j := i + bytes.IndexByte(v2[i:], ']')
	ostecen := append(append([]byte{}, v2[:i]...), []byte("/ByteRange [0 999999999999999999999999 999999999999999999999999 999999999999999999999999]")...)
	ostecen = append(ostecen, v2[j+1:]...)
	p := Potpisi(ostecen)
	if len(p) != 1 || p[0].Ime != "Ana Anić" {
		t.Errorf("potpisa %d, očekivan samo drugi: %+v", len(p), p)
	}
	// preljev pri zbrajanju c+d i raspon izvan dokumenta
	for _, raspon := range []string{
		"[0 10 20 9223372036854775807]",
		"[0 10 9223372036854775807 20]",
		"[0 9223372036854775807 10 20]",
		"[0 10 20 9223372036854775808]",
		"[0 -1 20 30]",
	} {
		prazan := []byte("%PDF-1.4 /ByteRange " + raspon + " /Contents <00>")
		if got := Potpisi(prazan); len(got) != 0 {
			t.Errorf("%s: pročitan potpis iz oštećenog raspona", raspon)
		}
	}
}

// Vrijeme potpisa u rječniku čita se i u UTC-u i s pomakom vremenske zone;
// kad polja nema ili je datum neispravan, vraća se nulto vrijeme.
func TestVrijemePotpisa(t *testing.T) {
	ocekivano := time.Date(2026, 4, 10, 12, 30, 45, 0, time.UTC)
	for _, s := range []struct {
		naziv   string
		rjecnik string
		zeljeno time.Time
	}{
		{"UTC sa Z", `/M (D:20260410123045Z)`, ocekivano},
		{"bez pomaka", `/M (D:20260410123045)`, ocekivano},
		{"pozitivni pomak", `/M (D:20260410143045+02'00')`, ocekivano},
		{"negativni pomak", `/M (D:20260410073045-05'00')`, ocekivano},
		{"bez polja M", `/Type /Sig`, time.Time{}},
		{"neispravan datum", `/M (D:20261345120000+02'00')`, time.Time{}},
	} {
		got := vrijemePotpisa(s.rjecnik)
		if s.zeljeno.IsZero() {
			if !got.IsZero() {
				t.Errorf("%s: dobiveno %v, očekivano nulto vrijeme", s.naziv, got)
			}
			continue
		}
		if !got.Equal(s.zeljeno) {
			t.Errorf("%s: dobiveno %v, očekivano %v", s.naziv, got, s.zeljeno)
		}
	}
}
