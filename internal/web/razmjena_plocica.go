package web

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/razmjena"
)

// Razmjena na naslovnoj: s kojim čvorovima se ovaj čvor usklađuje, koliko
// još zaostaje, dokle je stigla arhiva i odakle dolazi prognoza. Kad je sve
// usklađeno, jedan redak; inače brojke koje se osvježavaju same, da se prva
// razmjena novog čvora može pratiti bez terminala.

// RazmjenaFunc daje stanje razmjene ovog čvora.
type RazmjenaFunc func(ctx context.Context) RazmjenaStanje

// SetRazmjena uključuje pločicu razmjene.
func (s *Server) SetRazmjena(f RazmjenaFunc) { s.razmjena = f }

// CvorRazmjene je jedan upareni čvor na pločici
type CvorRazmjene struct {
	Naziv      string
	Dostupnost string // online, offline, never
	Zadnja     *time.Time
	Primljeno  int  // u zadnjoj razmjeni
	Poslano    int  // u zadnjoj razmjeni
	Zaostaje   int  // naših verzija koje taj čvor još nema (do 5000)
	JosPrima   bool // taj čvor ima verzija koje ovaj još nema
	Neuspjelih int
	SamoDolazi bool   // javlja se sam (kroz tunel), ovaj čvor ga ne može nazvati
	Verzija    string // izdanje programa na kojem radi; prazno = ne javlja ga
	Razlicita  bool   // radi na drugom izdanju od ovog čvora (ili starijem koji ga ne javlja)
	// Put je naziv puta zadnje razmjene (LAN sync, SERVER sync, Tailscale,
	// WEB sync), RTTMs njezin RTT (0: ne zna se), a RazlogPuta zašto ne ide
	// boljim putem. Sirova greška razmjene nosi adrese, pa pločica nema nju,
	// nego rečenicu razloga.
	Put        string
	RTTMs      int
	RazlogPuta razmjena.RazlogPuta
	// PonovnoU je kad WEB sync s tim računalom pokušava ponovno nakon
	// pauze (puni ga F3b); nula: ne zna se
	PonovnoU time.Time
	// PrekoPosluzitelja je ime poslužitelja (ili „poslužitelja”) preko
	// kojeg podaci stižu u dva kruga kad ovo računalo do tog nema puta;
	// prazno: tako ne ide
	PrekoPosluzitelja string
}

// Razlog je razlog puta rečenicom za pločicu. „Ne javlja se ni na jednoj
// adresi” ne stoji uz računalo koje je na mreži: ono se nedavno samo javilo
// (npr. laptop izvan kuće na javnu adresu), a ovo ga ne može nazvati. Do
// računala bez puta podaci idu preko poslužitelja, pa to stoji umjesto
// prolaznog razloga.
func (c CvorRazmjene) Razlog() string {
	switch {
	case c.PrekoPosluzitelja != "" && !c.RazlogTrajan():
		return "SERVER sync, preko " + c.PrekoPosluzitelja + ": podaci stižu do 10 min kasnije."
	case c.RazlogPuta == razmjena.RazlogPutaBezOdgovora && c.Dostupnost == "online":
		return ""
	case c.RazlogPuta == razmjena.RazlogPutaPauza && !c.PonovnoU.IsZero():
		return strings.TrimSuffix(razlogRijecima(c.RazlogPuta, c.Put), ".") +
			", a WEB sync pokušava ponovno u " + c.PonovnoU.In(models.Zagreb).Format("15:04") + "."
	}
	return razlogRijecima(c.RazlogPuta, c.Put)
}

// RazlogTrajan: razlog se sam ne popravi, pa traži čovjeka
func (c CvorRazmjene) RazlogTrajan() bool { return c.RazlogPuta.Trajan() }

// ArhivaRazmjene je napredak arhive paketima
type ArhivaRazmjene struct {
	UKazalu     int
	Vlastitih   int
	Ugradjeno   int
	Ceka        int
	CekaBajtova int64
	Stiglo      int // stigli su, a još nisu ugrađeni
	NePrati     int
	Odbijeno    int
	Trenutno    string
	// Zapele su rečenice o paketima koji nisu ugrađeni ili objavljeni jer bi
	// nestala očitanja; ZapeleJos je koliko ih još ima izvan popisa
	Zapele    []string
	ZapeleJos int
}

// PrognozaRazmjene kaže tko izdaje prognozu
type PrognozaRazmjene struct {
	Izdaje    bool
	Ima       bool
	Izdavac   string
	Izdano    time.Time // sat na koji se izdanje odnosi
	Nastalo   time.Time // kad je izračunato
	Primljeno bool
}

// RazmjenaStanje je sve što pločica prikazuje
type RazmjenaStanje struct {
	UMrezi         bool
	Verzija        string // izdanje programa ovog čvora
	Signal         string // redak o WEB syncu prema sastajalištu (signal_natpis.go)
	Cvorovi        []CvorRazmjene
	Upozorenja     []string
	Arhiva         ArhivaRazmjene
	SadrzajCeka    int
	SadrzajBajtova int64
	Prognoza       PrognozaRazmjene
	// Disk su upozorenja da na disku čvora ostaje malo mjesta; vide se i kad
	// čvor nije u mreži, a na „sve je usklađeno” ne utječu
	Disk []DiskRazmjene
	// Neprocitano javlja da se stanje razmjene nije dalo pročitati (npr. baza
	// je zauzeta ili je rok istekao), pa se takav ishod ne pamti kao stanje
	// oznake u gornjoj traci
	Neprocitano bool
	// NevidljivihIspravaka je koliko ispravaka čeka pregled u Održavanju
	// baze; puni se samo za karticu Sustav, koju vide glavni rukovoditelj, voditelj
	// Glavnog centra i zamjenici
	NevidljivihIspravaka int
}

// DiskRazmjene je disk čvora na kojem ostaje malo mjesta
type DiskRazmjene struct {
	Poruka string // na kojem je disku i koliko je mjesta ostalo
	Savjet string // što učiniti; vide ga svi, pa i osoba za tim računalom
}

// Sredeno javlja je li sve usklađeno, pa pločica može biti jedan redak
func (r RazmjenaStanje) Sredeno() bool {
	if !r.UMrezi || len(r.Upozorenja) > 0 || len(r.Cvorovi) == 0 || r.Arhiva.Ceka > 0 || len(r.Arhiva.Zapele) > 0 || r.SadrzajCeka > 0 || r.PrognozaKasni() {
		return false
	}
	for _, c := range r.Cvorovi {
		if !c.uskladjen() {
			return false
		}
	}
	return true
}

// uskladjen: računalo je na mreži, ništa se ne čeka i nema razloga koji
// traži čovjeka. Prolazni razlog (npr. podaci idu preko poslužitelja jer se
// računalo ne javlja u lokalnoj mreži) ne smeta: podaci stižu.
func (c CvorRazmjene) uskladjen() bool {
	return c.Dostupnost == "online" && c.Zaostaje == 0 && !c.JosPrima && !c.Razlicita && !c.RazlogTrajan()
}

// PrognozaKasni javlja da zadnje izdanje nije novije od tri sata
func (r RazmjenaStanje) PrognozaKasni() bool {
	return r.Prognoza.Ima && time.Since(r.Prognoza.Nastalo) > 3*time.Hour
}

// ArhivaPostotak je ugrađeni dio onoga što ovaj čvor prati
func (r RazmjenaStanje) ArhivaPostotak() int {
	n := r.Arhiva.Ugradjeno + r.Arhiva.Ceka
	if n == 0 {
		return 100
	}
	return 100 * r.Arhiva.Ugradjeno / n
}

// ShowRazmjena vraća pločicu kao dio stranice
func (s *Server) ShowRazmjena(w http.ResponseWriter, r *http.Request) {
	if s.razmjena == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	st := s.stanjeRazmjene(r.Context())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := razmjenaTmpl.Execute(w, st); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// prije kaže koliko je davno nešto bilo, riječima
func prije(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "upravo"
	case d < time.Hour:
		return "prije " + strconv.Itoa(int(d.Minutes())) + " min"
	case d < 48*time.Hour:
		return fmt.Sprintf("prije %d h", int(d.Hours()))
	}
	return t.In(models.Zagreb).Format("2.1. u 15:04")
}

func megabajta(b int64) string {
	mb := float64(b) / 1e6
	if mb < 10 {
		return strings.Replace(strconv.FormatFloat(mb, 'f', 1, 64), ".", ",", 1) + " MB"
	}
	return strconv.FormatFloat(mb, 'f', 0, 64) + " MB"
}

var razmjenaTmpl = template.Must(template.New("razmjena").Funcs(template.FuncMap{
	"prije":   prije,
	"mb":      megabajta,
	"sat":     func(t time.Time) string { return t.In(models.Zagreb).Format("2.1. u 15 h") },
	"vrijeme": func(t time.Time) string { return t.In(models.Zagreb).Format("15:04") },
	"prijePtr": func(t *time.Time) string {
		if t == nil {
			return "nikad"
		}
		return prije(*t)
	},
	"zbroj": func(a, b int) int { return a + b },
	"cekajuUgradnju": func(n int) string {
		return strconv.Itoa(n) + " " + models.UzBrojHR(n, "paket čeka ugradnju", "paketa čekaju ugradnju", "paketa čeka ugradnju")
	},
	"icon": func(name string) template.HTML {
		return template.HTML(`<svg class="icon" aria-hidden="true"><use href="/static/img/icons.svg#` + template.HTMLEscapeString(name) + `"/></svg>`)
	},
}).Parse(`
<div class="razmjena-plocica">
  <div class="kisa-slivova-glava">
    <h2 class="section-title">{{icon "refresh-cw"}} Razmjena s računalima</h2>
    <span class="reg-card-sub">{{if .Verzija}}ovo računalo na {{.Verzija}} · {{end}}osvježava se sama · <a href="/sinkronizacija">Stanje razmjene</a></span>
  </div>
  {{range .Disk}}<div class="razmjena-upozorenje">{{icon "triangle-alert"}} {{.Poruka}} {{.Savjet}}</div>{{end}}
  {{if .UMrezi}}{{with .Signal}}<p class="reg-card-sub">{{.}}</p>{{end}}{{end}}
  {{if not .UMrezi}}
  <p class="reg-card-sub">Ovo računalo nije ni u jednoj mreži, pa se ni s kim ne usklađuje. <a href="/settings">Ovo računalo i mreža</a></p>
  {{else if .Sredeno}}
  <div class="vrijeme-stanje-mirno">
    <span class="vrijeme-zelena-kvacica">{{icon "check"}}</span>
    <div class="vrijeme-mirno-tekst">
      <div class="vrijeme-mirno-naslov">Sve je usklađeno s {{len .Cvorovi}} {{if eq (len .Cvorovi) 1}}računalom{{else}}računala{{end}}.</div>
      <div class="reg-card-sub">{{range $i, $c := .Cvorovi}}{{if $i}} · {{end}}{{$c.Naziv}}{{if $c.Verzija}} na {{$c.Verzija}}{{end}}: zadnja razmjena {{prijePtr $c.Zadnja}}{{with $c.Put}}, {{.}}{{end}}{{with $c.RTTMs}}, {{.}} ms{{end}}{{end}}{{with .Prognoza}}{{if .Ima}} · prognoza {{if $.Prognoza.Izdaje}}se izdaje ovdje{{else}}s računala {{.Izdavac}}{{end}}, zadnja za {{sat .Izdano}}{{end}}{{end}}</div>
      {{range .Cvorovi}}{{if not .SamoDolazi}}{{if .Razlog}}<div class="reg-card-sub">{{.Naziv}}: {{.Razlog}}</div>{{end}}{{end}}{{end}}
    </div>
  </div>
  {{else}}
  {{range .Upozorenja}}<div class="razmjena-upozorenje">{{icon "triangle-alert"}} {{.}}</div>{{end}}
  <div class="table-responsive"><table class="data-table razmjena-tablica">
    <thead><tr><th>Računalo</th><th>Stanje</th><th>Zadnja razmjena</th><th style="text-align:right;">primljeno / poslano</th><th>Usklađenost</th></tr></thead>
    <tbody>
    {{range .Cvorovi}}<tr>
      <td><strong>{{.Naziv}}</strong>{{if .Verzija}}<div class="reg-card-sub">{{.Verzija}}{{if .Razlicita}} — drukčija od ovog računala{{end}}</div>{{else if .Razlicita}}<div class="reg-card-sub">starija inačica (ne javlja je)</div>{{end}}</td>
      <td>{{if eq .Dostupnost "online"}}<span class="badge badge-active">na mreži</span>{{else if eq .Dostupnost "never"}}<span class="badge badge-inactive">još nikad</span>{{else}}<span class="badge badge-pending">ne odgovara</span>{{end}}</td>
      <td>{{prijePtr .Zadnja}}{{if .Put}}<div class="reg-card-sub">{{.Put}}{{if .RTTMs}}, {{.RTTMs}} ms{{end}}</div>{{end}}{{if .SamoDolazi}}<div class="reg-card-sub">javlja se kroz tunel; ovo računalo njega ne može nazvati</div>{{else if .Razlog}}<div class="{{if .RazlogTrajan}}razmjena-upozorenje{{else}}reg-card-sub{{end}}">{{.Razlog}}</div>{{end}}</td>
      <td class="mono" style="text-align:right;">{{.Primljeno}} / {{.Poslano}}</td>
      <td>{{if .Zaostaje}}šalje se još {{if ge .Zaostaje 5000}}više od 5000{{else}}{{.Zaostaje}}{{end}} verzija{{if .JosPrima}}; {{end}}{{end}}{{if .JosPrima}}prima se još{{end}}{{if and (not .Zaostaje) (not .JosPrima)}}usklađeno{{end}}</td>
    </tr>{{end}}
    </tbody>
  </table></div>
  {{with .Arhiva}}{{if .UKazalu}}
  <div class="razmjena-red">
    <strong>Arhiva vodostaja</strong>
    {{if or .Ceka .Ugradjeno}}
    <div class="razmjena-traka" role="progressbar" aria-valuenow="{{$.ArhivaPostotak}}" aria-valuemin="0" aria-valuemax="100"><span style="width:{{$.ArhivaPostotak}}%"></span></div>
    <div class="reg-card-sub">ugrađeno {{.Ugradjeno}} od {{zbroj .Ugradjeno .Ceka}} paketa{{if .CekaBajtova}} · još se dohvaća {{mb .CekaBajtova}}{{end}}{{if .Stiglo}} · {{cekajuUgradnju .Stiglo}}{{end}}{{if .Trenutno}} · upravo: {{.Trenutno}}{{end}}{{if .NePrati}} · {{.NePrati}} ne prati (pretplata){{end}}{{if .Odbijeno}} · {{.Odbijeno}} se ne da ugraditi (vidi dnevnik){{end}}</div>
    {{else}}
    <div class="reg-card-sub">{{.UKazalu}} paketa u kazalu{{if .Vlastitih}}, {{.Vlastitih}} izdalo ovo računalo{{end}}{{if .NePrati}}; {{.NePrati}} ne prati (pretplata){{end}}</div>
    {{end}}
    {{range .Zapele}}<div class="razmjena-upozorenje">{{icon "triangle-alert"}} {{.}}</div>{{end}}
    {{if .ZapeleJos}}<div class="razmjena-upozorenje">Ima ih još {{.ZapeleJos}}, vidi dnevnik.</div>{{end}}
  </div>
  {{end}}{{end}}
  {{if .SadrzajCeka}}<div class="razmjena-red"><strong>Sadržaj</strong> <span class="reg-card-sub">čeka dohvat {{.SadrzajCeka}} (PDF-ovi, slike, paketi){{if .SadrzajBajtova}}, {{mb .SadrzajBajtova}}{{end}}</span></div>{{end}}
  {{with .Prognoza}}
  <div class="razmjena-red"><strong>Prognoza</strong>
    <span class="reg-card-sub">{{if .Izdaje}}izdaje je ovo računalo{{else if .Primljeno}}izdaje je računalo {{.Izdavac}}{{else if .Ima}}ovo računalo je više ne izdaje; čeka se izdanje s računala koje je izdaje{{else}}još nijedno izdanje{{end}}{{if .Ima}} · zadnje izdanje za {{sat .Izdano}}, {{if .Primljeno}}stiglo{{else}}izračunato{{end}} u {{vrijeme .Nastalo}}{{end}}</span>
    {{if $.PrognozaKasni}}<div class="razmjena-upozorenje">{{icon "triangle-alert"}} Zadnje izdanje je starije od tri sata.</div>{{end}}
  </div>
  {{end}}
  {{end}}
</div>
`))
