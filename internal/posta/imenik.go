package posta

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Adresar tvrtke (Global Address List) preko Exchangea: traženje osobe po
// imenu ili adresi, s telefonima i funkcijom iz imenika sustava Windows.

// Kontakt iz adresara tvrtke
type Kontakt struct {
	Ime      string
	Email    string
	Mobitel  string
	Telefon  string
	Funkcija string
	Odjel    string
	Ured     string
	Tvrtka   string
}

// Imenik traži osobe u adresaru tvrtke po dijelu imena ili adrese
func Imenik(ctx context.Context, p Postavke, r Racun, upit string) ([]Kontakt, error) {
	upit = strings.TrimSpace(upit)
	if upit == "" {
		return nil, nil
	}
	if !p.ews() {
		return nil, fmt.Errorf("adresar se čita samo preko Exchange Web Services")
	}
	podaci, err := ewsPozoviSirovo(ctx, p, r, `<m:ResolveNames ReturnFullContactData="true" SearchScope="ActiveDirectory"><m:UnresolvedEntry>`+xmlAttr(upit)+`</m:UnresolvedEntry></m:ResolveNames>`, granicaOdgovora)
	if err != nil {
		return nil, err
	}
	var o struct {
		Poruke []struct {
			Ishod string `xml:"ResponseClass,attr"`
			Kod   string `xml:"ResponseCode"`
			Tekst string `xml:"MessageText"`
			Rez   []struct {
				Mailbox ewsMailbox `xml:"Mailbox"`
				Contact struct {
					DisplayName    string `xml:"DisplayName"`
					JobTitle       string `xml:"JobTitle"`
					Department     string `xml:"Department"`
					OfficeLocation string `xml:"OfficeLocation"`
					CompanyName    string `xml:"CompanyName"`
					Phones         []struct {
						Key string `xml:"Key,attr"`
						V   string `xml:",chardata"`
					} `xml:"PhoneNumbers>Entry"`
				} `xml:"Contact"`
			} `xml:"ResolutionSet>Resolution"`
		} `xml:"Body>ResolveNamesResponse>ResponseMessages>ResolveNamesResponseMessage"`
	}
	if err := xml.Unmarshal(podaci, &o); err != nil {
		return nil, fmt.Errorf("odgovor Exchangea nije čitljiv: %w", err)
	}
	if len(o.Poruke) == 0 {
		return nil, fmt.Errorf("Exchange nije odgovorio na upit adresaru")
	}
	m := o.Poruke[0]
	if m.Ishod != "Success" && m.Kod != "ErrorNameResolutionNoResults" && m.Kod != "ErrorNameResolutionMultipleResults" {
		return nil, fmt.Errorf("Exchange: %s", m.Tekst)
	}
	var out []Kontakt
	for _, x := range m.Rez {
		k := Kontakt{Ime: x.Contact.DisplayName, Email: strings.ToLower(x.Mailbox.EmailAddress), Funkcija: x.Contact.JobTitle,
			Odjel: x.Contact.Department, Ured: x.Contact.OfficeLocation, Tvrtka: x.Contact.CompanyName}
		if k.Ime == "" {
			k.Ime = x.Mailbox.Name
		}
		for _, t := range x.Contact.Phones {
			v := strings.TrimSpace(t.V)
			if v == "" {
				continue
			}
			switch t.Key {
			case "MobilePhone":
				k.Mobitel = v
			case "BusinessPhone", "PrimaryPhone":
				if k.Telefon == "" {
					k.Telefon = v
				}
			}
		}
		out = append(out, k)
	}
	return out, nil
}

// SamoZnamenke ostavlja znamenke prvog broja i hrvatski pozivni +385
// pretvara u vodeću nulu, pa su "+385 9x xxx xxx" i "09x-xxx-xxx" isti broj
func SamoZnamenke(s string) string {
	s = PrviBroj(s)
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	z := b.String()
	if strings.HasPrefix(z, "00385") {
		z = "0" + z[5:]
	} else if strings.HasPrefix(z, "385") && len(z) > 9 {
		z = "0" + z[3:]
	}
	return z
}

// PrviBroj uzima prvi broj kad ih adresar navodi više, odvojene zarezom ili točka-zarezom
func PrviBroj(s string) string {
	if i := strings.IndexAny(s, ",;/"); i > 0 && strings.Count(s, " ") > 1 {
		// kosa crta unutar broja (031/252-802) nije razdjelnik; zarez i točka-zarez jesu
		if s[i] != '/' {
			return strings.TrimSpace(s[:i])
		}
	}
	if i := strings.IndexAny(s, ",;"); i > 0 {
		return strings.TrimSpace(s[:i])
	}
	return strings.TrimSpace(s)
}

// FormatirajTelefon zapisuje broj kako ga goCOP vodi: 0xx-xxx-xxx, bez
// pozivnog +385, s crticama umjesto razmaka i kosih crta
func FormatirajTelefon(s string) string {
	z := SamoZnamenke(s)
	if z == "" {
		return strings.TrimSpace(s)
	}
	if strings.HasPrefix(s, "+") && !strings.HasPrefix(z, "0") {
		return "+" + z // strani broj ostaje međunarodni
	}
	switch {
	case len(z) == 9 && strings.HasPrefix(z, "0"):
		return z[:3] + "-" + z[3:6] + "-" + z[6:]
	case len(z) == 10 && strings.HasPrefix(z, "0"):
		return z[:3] + "-" + z[3:6] + "-" + z[6:]
	}
	return z
}

// Prijava sustava Windows vrijedi po vezi, pa se veze ne smiju dijeliti
// među korisnicima: svaki korisnik ima svoj klijent s vlastitim vezama,
// koje se drže otvorene da se ne prijavljuje pri svakom zahtjevu.
var klijenti sync.Map

// kljucSkupa miješa lozinku u ključ skupa veza (HMAC, ključ nastaje pri
// pokretanju): veza prijavljena jednom lozinkom ne služi drugoj. Već
// prijavljena veza ne traži novu prijavu, pa bi inače kriva lozinka, i
// tuđa osoba koja upiše isto ime, prošla vezom vlasnika računa.
var kljucSkupa = func() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}()

// Klijent u postavkama odvaja skupove veza istog korisnika (račun sustava
// od osobnog sandučića), a SvjezaVeza daje klijent izvan skupa, s vezom
// koja još nije prijavljena (pozivatelj je zatvori nakon zahtjeva).
func (p Postavke) ewsKlijentZa(r Racun) *http.Client {
	if p.SvjezaVeza {
		return p.noviEWSKlijent()
	}
	kljuc := p.kljucEWSKlijenta(r)
	if c, ok := klijenti.Load(kljuc); ok {
		return c.(*http.Client)
	}
	stvarni, _ := klijenti.LoadOrStore(kljuc, p.noviEWSKlijent())
	return stvarni.(*http.Client)
}

func (p Postavke) kljucEWSKlijenta(r Racun) string {
	m := hmac.New(sha256.New, kljucSkupa)
	m.Write([]byte(r.Korisnik + "\x00" + r.Lozinka))
	return fmt.Sprintf("%s\x00%s\x00%x\x00%p\x00%v\x00%s", p.ewsURL(), r.Korisnik, m.Sum(nil), p.TLS, p.DopustiBasic, p.Klijent)
}

// zaboraviEWSKlijent miče iz skupa klijent c čiju je prijavu poslužitelj
// odbio: veza mu nije prijavljena, a svaka kriva lozinka inače bi u skupu
// ostavila svoj klijent. Miče samo baš taj klijent, ne noviji istog ključa.
func (p Postavke) zaboraviEWSKlijent(r Racun, c *http.Client) {
	if p.SvjezaVeza {
		return
	}
	if klijenti.CompareAndDelete(p.kljucEWSKlijenta(r), c) {
		c.CloseIdleConnections()
	}
}

func (p Postavke) noviEWSKlijent() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if p.TLS != nil {
		// kopija: svaki klijent pri prvom zahtjevu dopuni svoje postavke
		tr.TLSClientConfig = p.TLS.Clone()
	}
	// jedna veza po korisniku: NTLM prijava vrijedi po vezi, pa se koraci
	// razgovora i svi kasniji zahtjevi nižu istom, već prijavljenom vezom
	tr.MaxConnsPerHost = 1
	tr.MaxIdleConnsPerHost = 1
	tr.IdleConnTimeout = 5 * time.Minute
	istek := p.Istek
	if istek <= 0 {
		istek = 2 * time.Minute
	}
	return &http.Client{Timeout: istek, Transport: tr}
}
