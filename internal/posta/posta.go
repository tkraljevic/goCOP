// Paket posta šalje e-poštu preko poslužitelja tvrtke (Exchange, SMTP):
// sastavi poruku s PDF privitkom, spoji se šifrirano (STARTTLS ili TLS),
// prijavi korisnikovim računom i preda poruke. Svaka poruka ide jednom
// primatelju, pa neispravna adresa ne zaustavlja ostale.
package posta

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Sigurnost veze s poslužiteljem
const (
	STARTTLS = "starttls" // port 587: veza počne otvoreno pa se šifrira (Exchange, zadano)
	TLS      = "tls"      // port 465: šifrirano od prvog bajta
)

// Postavke poslužitelja, iz gocop.toml
type Postavke struct {
	Nacin        string // ews (Exchange Web Services, kao Outlook) ili smtp
	Posluzitelj  string // za EWS: poslužitelj (owa.voda.hr) ili puni URL; za SMTP: poslužitelj
	Domena       string // domena sustava Windows (npr. voda.int), za prijavu DOMENA\korisnik
	Port         int
	Sigurnost    string
	DopustiBasic bool          // samo za testove: EWS prijava Basic umjesto NTLM-a
	TLS          *tls.Config   // samo za testove; nil = provjera certifikata poslužitelja
	Istek        time.Duration // najdulje trajanje jednog slanja; 0 = 2 minute
	// Klijent odvaja skup EWS veza: račun sustava (npr. "posta-pin") nikad
	// ne ide vezom koju je prijavio osobni sandučić istog imena
	Klijent string
	// SvjezaVeza traži novu EWS vezu koja nikad nije bila prijavljena i
	// zatvara je nakon zahtjeva: za provjeru lozinke, jer prijava sustava
	// Windows vrijedi po vezi i već prijavljena veza primi i krivu lozinku
	SvjezaVeza bool
}

// SpremaPoslano javlja ostaje li poslana poruka u korisnikovoj mapi Poslano
func (p Postavke) SpremaPoslano() bool { return p.ews() }

// Podesena javlja je li slanje uključeno
func (p Postavke) Podesena() bool { return strings.TrimSpace(p.Posluzitelj) != "" }

// Otisak opisuje poslužitelj kojem program predaje lozinku: način, adresa,
// port, zaštita veze (SMTP) i domena. Spremljena lozinka vezana je uz otisak
// i ne šalje se poslužitelju s drugim otiskom. Prazan je kad pošta nije
// podešena.
func (p Postavke) Otisak() string {
	if !p.Podesena() {
		return ""
	}
	domena := strings.ToLower(strings.TrimSpace(p.Domena))
	if p.ews() {
		return NacinEWS + "|" + strings.ToLower(p.ewsURL()) + "|" + domena
	}
	zastita := STARTTLS
	if p.Sigurnost == TLS {
		zastita = TLS
	}
	return fmt.Sprintf("%s|%s|%d|%s|%s", NacinSMTP, strings.ToLower(strings.TrimSpace(p.Posluzitelj)), p.port(), zastita, domena)
}

func (p Postavke) port() int {
	if p.Port > 0 {
		return p.Port
	}
	if p.Sigurnost == TLS {
		return 465
	}
	return 587
}

// Racun je korisnikova prijava na poslužitelj
type Racun struct {
	Korisnik string // korisničko ime ili adresa, kako ga poslužitelj traži
	Lozinka  string
}

// Privitak poruke
type Privitak struct {
	Ime       string
	Vrsta     string // npr. application/pdf
	Podaci    []byte
	ContentID string // za sliku ugrađenu u HTML (cid:), prazno za običan privitak
}

// Poruka jednom primatelju; za pismo iz sandučića može imati više
// primatelja i kopija, i biti odgovor na drugo pismo
type Poruka struct {
	Od         mail.Address
	Za         mail.Address
	Primatelji []mail.Address // kad je više njih; Za se tada ne gleda
	Kopija     []mail.Address
	Predmet    string
	Tekst      string
	HTML       string     // oblikovano tijelo; Tekst je tada inačica za stare klijente
	Ugradjene  []Privitak // slike na koje se HTML poziva s cid: (logo u potpisu)
	Privitci   []Privitak
	Kad        time.Time
	OdgovorNa  string // Message-ID pisma na koje se odgovara
	// BezKopije: poslana poruka ne ostaje u mapi Poslano pošiljatelja
	// (EWS SendOnly) — npr. PIN za prijavu, koji ne smije stajati u tuđem
	// sandučiću. SMTP ionako ne sprema kopiju, pa ga zanemaruje.
	BezKopije bool
}

// SviPrimatelji su adrese kojima se poruka predaje
func (p Poruka) SviPrimatelji() []mail.Address {
	out := append([]mail.Address{}, p.Primatelji...)
	if len(out) == 0 && p.Za.Address != "" {
		out = append(out, p.Za)
	}
	return append(out, p.Kopija...)
}

func adreseZaglavlje(a []mail.Address) string {
	var s []string
	for _, x := range a {
		s = append(s, x.String())
	}
	return strings.Join(s, ", ")
}

// ErrPrijava: poslužitelj je odbio korisničko ime ili lozinku
var ErrPrijava = errors.New("poslužitelj je odbio prijavu: lozinka nije ispravna ili je promijenjena")

// Sastavi daje poruku u obliku MIME, spremnu za predaju poslužitelju
func Sastavi(p Poruka) []byte {
	if p.Kad.IsZero() {
		p.Kad = time.Now()
	}
	granica := nasumicno(12)
	var b bytes.Buffer
	zaglavlje := func(k, v string) { fmt.Fprintf(&b, "%s: %s\r\n", k, v) }
	zaglavlje("From", p.Od.String())
	if len(p.Primatelji) > 0 {
		zaglavlje("To", adreseZaglavlje(p.Primatelji))
	} else {
		zaglavlje("To", p.Za.String())
	}
	if len(p.Kopija) > 0 {
		zaglavlje("Cc", adreseZaglavlje(p.Kopija))
	}
	zaglavlje("Subject", mime.QEncoding.Encode("utf-8", p.Predmet))
	if p.OdgovorNa != "" {
		zaglavlje("In-Reply-To", p.OdgovorNa)
		zaglavlje("References", p.OdgovorNa)
	}
	zaglavlje("Date", p.Kad.Format(time.RFC1123Z))
	domena := "gocop"
	if i := strings.LastIndex(p.Od.Address, "@"); i >= 0 {
		domena = p.Od.Address[i+1:]
	}
	zaglavlje("Message-ID", "<"+nasumicno(16)+"@"+domena+">")
	zaglavlje("MIME-Version", "1.0")
	zaglavlje("Content-Type", `multipart/mixed; boundary="`+granica+`"`)
	b.WriteString("\r\n")

	dioTeksta := func(vrsta, sadrzaj string) {
		zaglavlje("Content-Type", vrsta+"; charset=utf-8")
		zaglavlje("Content-Transfer-Encoding", "quoted-printable")
		b.WriteString("\r\n")
		qp := quotedprintable.NewWriter(&b)
		_, _ = qp.Write([]byte(strings.ReplaceAll(strings.ReplaceAll(sadrzaj, "\r\n", "\n"), "\n", "\r\n")))
		_ = qp.Close()
		b.WriteString("\r\n")
	}
	fmt.Fprintf(&b, "--%s\r\n", granica)
	if p.HTML != "" {
		// oblikovano pismo: tekst i HTML kao alternative, klijent bira;
		// HTML s ugrađenim slikama ide kao multipart/related
		alt := nasumicno(12)
		zaglavlje("Content-Type", `multipart/alternative; boundary="`+alt+`"`)
		b.WriteString("\r\n")
		fmt.Fprintf(&b, "--%s\r\n", alt)
		dioTeksta("text/plain", p.Tekst)
		fmt.Fprintf(&b, "--%s\r\n", alt)
		if len(p.Ugradjene) > 0 {
			rel := nasumicno(12)
			zaglavlje("Content-Type", `multipart/related; boundary="`+rel+`"; type="text/html"`)
			b.WriteString("\r\n")
			fmt.Fprintf(&b, "--%s\r\n", rel)
			dioTeksta("text/html", "<html><body>"+p.HTML+"</body></html>")
			for _, u := range p.Ugradjene {
				fmt.Fprintf(&b, "--%s\r\n", rel)
				zaglavlje("Content-Type", u.Vrsta)
				zaglavlje("Content-ID", "<"+u.ContentID+">")
				zaglavlje("Content-Disposition", `inline; filename="`+mime.QEncoding.Encode("utf-8", u.Ime)+`"`)
				zaglavlje("Content-Transfer-Encoding", "base64")
				b.WriteString("\r\n")
				enc := base64.StdEncoding.EncodeToString(u.Podaci)
				for len(enc) > 76 {
					b.WriteString(enc[:76] + "\r\n")
					enc = enc[76:]
				}
				b.WriteString(enc + "\r\n")
			}
			fmt.Fprintf(&b, "--%s--\r\n", rel)
		} else {
			dioTeksta("text/html", "<html><body>"+p.HTML+"</body></html>")
		}
		fmt.Fprintf(&b, "--%s--\r\n", alt)
	} else {
		dioTeksta("text/plain", p.Tekst)
	}

	for _, pr := range p.Privitci {
		vrsta := pr.Vrsta
		if vrsta == "" {
			vrsta = "application/octet-stream"
		}
		ime := mime.QEncoding.Encode("utf-8", pr.Ime)
		fmt.Fprintf(&b, "--%s\r\n", granica)
		zaglavlje("Content-Type", vrsta+`; name="`+ime+`"`)
		zaglavlje("Content-Disposition", `attachment; filename="`+ime+`"`)
		zaglavlje("Content-Transfer-Encoding", "base64")
		b.WriteString("\r\n")
		enc := base64.StdEncoding.EncodeToString(pr.Podaci)
		for len(enc) > 76 {
			b.WriteString(enc[:76] + "\r\n")
			enc = enc[76:]
		}
		b.WriteString(enc + "\r\n")
	}
	fmt.Fprintf(&b, "--%s--\r\n", granica)
	return b.Bytes()
}

func nasumicno(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// Imena vraća korisnička imena kojima se vrijedi pokušati prijaviti: upisano
// ime i, kad je upisano kao adresa, a domena je poznata, DOMENA\korisnik
func (p Postavke) Imena(korisnik string) []string {
	korisnik = strings.TrimSpace(korisnik)
	out := []string{korisnik}
	if p.Domena != "" && !strings.Contains(korisnik, "\\") {
		if i := strings.Index(korisnik, "@"); i > 0 {
			out = append(out, p.Domena+"\\"+korisnik[:i])
		} else {
			out = append(out, p.Domena+"\\"+korisnik)
		}
	}
	return out
}

// Prijavi se spoji i prijavi bez slanja i vrati korisničko ime kojim je
// prijava prošla; za Exchange to može biti i DOMENA\korisnik
func Prijavi(ctx context.Context, p Postavke, r Racun) (string, error) {
	if p.ews() {
		return ewsPrijavi(ctx, p, r)
	}
	return r.Korisnik, Provjeri(ctx, p, r)
}

// Provjeri se spoji i prijavi, bez slanja: za provjeru nove lozinke
func Provjeri(ctx context.Context, p Postavke, r Racun) error {
	if p.ews() {
		return ewsProvjeri(ctx, p, r)
	}
	c, err := spoji(ctx, p, r)
	if err != nil {
		return err
	}
	_ = c.Quit()
	return nil
}

// Posalji predaje poruke poslužitelju jednom vezom. Greška veze ili prijave
// vraća se kao druga vrijednost i tada nije poslano ništa; inače prvi popis
// ima grešku za svaku poruku koju poslužitelj nije primio (nil = primljena).
func Posalji(ctx context.Context, p Postavke, r Racun, poruke []Poruka) ([]error, error) {
	return PosaljiRedom(ctx, p, r, poruke, nil)
}

// PosaljiRedom je Posalji koji ishod svake poruke javi čim se zna (javi,
// smije biti nil), pa pozivatelj zapis o predanom pismu ne čeka do kraja
// slanja. Pismo bez potvrde poslužitelja ima grešku ErrNeZnaSeJeLiPoslano. Za
// grešku veze ili prijave, kad nije poslano ništa, ne javlja.
func PosaljiRedom(ctx context.Context, p Postavke, r Racun, poruke []Poruka, javi func(i int, err error)) ([]error, error) {
	if javi == nil {
		javi = func(int, error) {}
	}
	if p.ews() {
		return ewsPosalji(ctx, p, r, poruke, javi)
	}
	c, err := spoji(ctx, p, r)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	greske := make([]error, len(poruke))
	for i, m := range poruke {
		greske[i] = predaj(c, m)
		javi(i, greske[i])
		if greske[i] != nil && c.Reset() != nil {
			// veza je pukla: ostale poruke nisu predane
			for j := i + 1; j < len(poruke); j++ {
				greske[j] = fmt.Errorf("veza s poslužiteljem je prekinuta")
				javi(j, greske[j])
			}
			return greske, nil
		}
	}
	_ = c.Quit()
	return greske, nil
}

func predaj(c *smtp.Client, m Poruka) error {
	if err := c.Mail(m.Od.Address); err != nil {
		return fmt.Errorf("pošiljatelj odbijen: %w", err)
	}
	for _, a := range m.SviPrimatelji() {
		if err := c.Rcpt(a.Address); err != nil {
			return fmt.Errorf("adresa %s odbijena: %w", a.Address, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(Sastavi(m)); err != nil {
		return err
	}
	return potvrdaPrimitka(w.Close())
}

// potvrdaPrimitka: pismo je predano, a odgovor na njega nije odbijanje nego
// prekid veze, pa se ne zna je li primljeno
func potvrdaPrimitka(err error) error {
	var odbijeno *textproto.Error
	if err == nil || errors.As(err, &odbijeno) {
		return err
	}
	return ErrNeZnaSeJeLiPoslano
}

func spoji(ctx context.Context, p Postavke, r Racun) (*smtp.Client, error) {
	c, err := spojiBezPrijave(ctx, p)
	if err != nil {
		return nil, err
	}
	if ok, _ := c.Extension("AUTH"); ok {
		if err := c.Auth(&prijava{korisnik: r.Korisnik, lozinka: r.Lozinka}); err != nil {
			c.Close()
			var te *textproto.Error
			if errors.As(err, &te) && (te.Code == 535 || te.Code == 534) {
				return nil, ErrPrijava
			}
			return nil, fmt.Errorf("prijava na poslužitelj: %w", err)
		}
	}
	return c, nil
}

// spojiBezPrijave otvori šifriranu vezu do prijave
func spojiBezPrijave(ctx context.Context, p Postavke) (*smtp.Client, error) {
	if !p.Podesena() {
		return nil, fmt.Errorf("poslužitelj e-pošte nije upisan u gocop.toml ([posta])")
	}
	istek := p.Istek
	if istek <= 0 {
		istek = 2 * time.Minute
	}
	host := strings.TrimSpace(p.Posluzitelj)
	adresa := net.JoinHostPort(host, strconv.Itoa(p.port()))
	tlsCfg := p.TLS
	if tlsCfg == nil {
		tlsCfg = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	}
	d := net.Dialer{Timeout: 20 * time.Second}
	var conn net.Conn
	var err error
	if p.Sigurnost == TLS {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: tlsCfg}).DialContext(ctx, "tcp", adresa)
	} else {
		conn, err = d.DialContext(ctx, "tcp", adresa)
	}
	if err != nil {
		return nil, fmt.Errorf("poslužitelj %s nije dostupan: %w", adresa, err)
	}
	_ = conn.SetDeadline(time.Now().Add(istek))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("poslužitelj %s: %w", adresa, err)
	}
	ime, _ := os.Hostname()
	if ime == "" {
		ime = "gocop"
	}
	if err := c.Hello(ime); err != nil {
		c.Close()
		return nil, err
	}
	if p.Sigurnost != TLS {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			c.Close()
			return nil, fmt.Errorf("poslužitelj %s ne nudi šifriranu vezu (STARTTLS)", host)
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			c.Close()
			return nil, fmt.Errorf("šifrirana veza s %s nije uspostavljena: %w", host, err)
		}
	}
	return c, nil
}

// prijava: PLAIN ili LOGIN, što poslužitelj nudi; Exchange redovito nudi LOGIN
type prijava struct {
	korisnik, lozinka, nacin string
}

func (p *prijava) Start(s *smtp.ServerInfo) (string, []byte, error) {
	if !s.TLS {
		return "", nil, errors.New("prijava bez šifrirane veze nije dopuštena")
	}
	switch {
	case slices.Contains(s.Auth, "PLAIN"):
		p.nacin = "PLAIN"
		return "PLAIN", []byte("\x00" + p.korisnik + "\x00" + p.lozinka), nil
	case slices.Contains(s.Auth, "LOGIN"):
		p.nacin = "LOGIN"
		return "LOGIN", nil, nil
	}
	return "", nil, fmt.Errorf("poslužitelj ne nudi prijavu lozinkom (nudi: %s)", strings.Join(s.Auth, ", "))
}

func (p *prijava) Next(upit []byte, jos bool) ([]byte, error) {
	if !jos {
		return nil, nil
	}
	if p.nacin == "LOGIN" {
		u := strings.ToLower(string(upit))
		switch {
		case strings.Contains(u, "user"):
			return []byte(p.korisnik), nil
		case strings.Contains(u, "pass"):
			return []byte(p.lozinka), nil
		}
	}
	return nil, fmt.Errorf("neočekivan upit poslužitelja pri prijavi: %q", upit)
}

// Adrese razdvaja popis adresa pisan zarezom, točka-zarezom ili razmakom i
// vraća ispravne, bez ponavljanja
func Adrese(s string) []string {
	var out []string
	for _, dio := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
		a, err := mail.ParseAddress(strings.Trim(dio, "<>"))
		if err != nil {
			continue
		}
		adr := strings.ToLower(a.Address)
		if !slices.Contains(out, adr) {
			out = append(out, adr)
		}
	}
	return out
}

// NeispravneAdrese vraća dijelove polja adresa koji izgledaju kao adresa
// (imaju @), a nisu ispravni; Adrese ih preskače, pa bi pismo bez riječi
// otišlo bez tog primatelja. Ime uz adresu („Ana Anić <ana@voda.hr>”) nije
// adresa i ne javlja se.
func NeispravneAdrese(s string) []string {
	var out []string
	for _, dio := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
		if !strings.Contains(dio, "@") {
			continue
		}
		if _, err := mail.ParseAddress(strings.Trim(dio, "<>")); err != nil {
			out = append(out, dio)
		}
	}
	return out
}

// ocistiNevidljivo miče iz polja adresa nevidljive znakove (BOM, nulti
// razmak, smjer pisanja), a druge razmake osim novog retka svodi na običan
// razmak
func ocistiNevidljivo(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r':
			return r
		case unicode.Is(unicode.Cf, r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		}
		return r
	}, s)
}

// jeJedanOd javlja je li znak jedan od zadanih
func jeJedanOd(r rune, znakovi ...rune) bool {
	return slices.Contains(znakovi, r)
}

// jeOtvoreni javlja je li znak navodnik koji može otvoriti ime na početku
// dijela polja
func jeOtvoreni(r rune) bool {
	return jeJedanOd(r, '"', '\'', '„', '“', '‘')
}

// jeZavrsni javlja je li znak završni par navodniku koji je otvorio ime
func jeZavrsni(otv, r rune) bool {
	switch otv {
	case '„', '“':
		return r == '”' || r == '“'
	case '‘':
		return r == '’'
	}
	return r == otv
}

// zavrsavaDio javlja stoji li iza završnog navodnika, možda uz razmake, predah
// dijela (<, @, zarez, točka-zarez) ili kraj retka. Tako se navodnik u
// „"Anić, Ana <…>; "Ivić, Ivo" <…>” ne spoji s prvim navodnikom iza
// točke-zareza, jer iza njega piše ime.
func zavrsavaDio(znakovi []rune, od int) bool {
	for ; od < len(znakovi) && (znakovi[od] == ' ' || znakovi[od] == '\t'); od++ {
	}
	return od == len(znakovi) || slices.Contains([]rune{'<', '@', ',', ';', '\n', '\r'}, znakovi[od])
}

// nadjiZavrsni traži završni navodnik u istom retku; -1 kad ga nema ili kad
// iza njega ne slijedi predah dijela
func nadjiZavrsni(znakovi []rune, od int) int {
	otv := znakovi[od]
	for i := od + 1; i < len(znakovi); i++ {
		if znakovi[i] == '\n' || znakovi[i] == '\r' {
			return -1
		}
		if jeZavrsni(otv, znakovi[i]) {
			if zavrsavaDio(znakovi, i+1) {
				return i
			}
			return -1
		}
	}
	return -1
}

// dijeliAdrese dijeli polje na dijelove po zarezu, točki-zarezu ili novom
// retku. Zarez ili točka-zarez unutar navodnika koji otvaraju ime na početku
// dijela i imaju završni par u istom retku ne dijele. Novi redak dijeli uvijek.
func dijeliAdrese(s string) []string {
	znakovi := []rune(s)
	var dijelovi []string
	od := 0
	naPocetku := true
	for i := 0; i < len(znakovi); i++ {
		r := znakovi[i]
		if jeJedanOd(r, '\n', '\r') {
			dijelovi = append(dijelovi, string(znakovi[od:i]))
			od = i + 1
			naPocetku = true
			continue
		}
		if naPocetku && jeOtvoreni(r) {
			if kraj := nadjiZavrsni(znakovi, i); kraj > i {
				i = kraj
				naPocetku = false
				continue
			}
		}
		if jeJedanOd(r, ',', ';') {
			dijelovi = append(dijelovi, string(znakovi[od:i]))
			od = i + 1
			naPocetku = true
		} else if !jeJedanOd(r, ' ', '\t') {
			naPocetku = false
		}
	}
	return append(dijelovi, string(znakovi[od:]))
}

// skiniVanjskeNavodnike skida navodnike ako su na oba kraja adrese; bez njih
// vraća uklonjeni tekst i je li bilo skinuto
func skiniVanjskeNavodnike(s string) (string, bool) {
	bilo := false
	for {
		znakovi := []rune(strings.TrimSpace(s))
		if len(znakovi) < 2 || !jeOtvoreni(znakovi[0]) || !jeZavrsni(znakovi[0], znakovi[len(znakovi)-1]) {
			return strings.TrimSpace(s), bilo
		}
		s = string(znakovi[1 : len(znakovi)-1])
		bilo = true
	}
}

// procitajAdresu čita adresu kakva jest; navodnike oko cijele adrese skida
// samo ako ih ima na oba kraja i ako tako prođe
func procitajAdresu(n string) (*mail.Address, error) {
	a, err := mail.ParseAddress(n)
	cist, bilo := skiniVanjskeNavodnike(n)
	if err == nil && !bilo {
		return a, nil
	}
	if bilo {
		if a2, err2 := mail.ParseAddress(cist); err2 == nil {
			return a2, nil
		}
	}
	return a, err
}

// DodatneAdrese čita dodatne primatelje akta. Za razliku od Adrese vraća i
// sve što nije adresa, i kad nema @, da se akt ne pošalje samo nekima. Između
// zareza ili točke-zareza smije stajati adresa, ime s adresom
// („Ana Anić <ana@primjer.hr>”) ili više adresa odvojenih razmakom.
func DodatneAdrese(s string) (ispravne, krive []string) {
	for _, dio := range dijeliAdrese(ocistiNevidljivo(s)) {
		adrese, sporne := adreseDijela(strings.TrimSpace(dio))
		krive = append(krive, sporne...)
		for _, n := range adrese {
			a, err := procitajAdresu(n)
			if err != nil {
				krive = append(krive, n)
			} else if adr := strings.ToLower(a.Address); !slices.Contains(ispravne, adr) {
				ispravne = append(ispravne, adr)
			}
		}
	}
	return ispravne, krive
}

// adreseDijela vraća adrese iz jednog dijela popisa: bez imena ispred adrese,
// a više adresa odvojenih razmakom svaku zasebno. Krivo je ono što u imenu
// sliči adresi, a nije ona iz šiljastih zagrada.
func adreseDijela(dio string) (adrese, krive []string) {
	if ime, adresa, ima := imeUNavodnicima(dio); ima && strings.Contains(ime, "@") {
		if drugaAdresa(ime, adresa) {
			krive = []string{ime}
		}
		return []string{adresa}, krive
	}
	if i := strings.LastIndex(dio, "<"); i > 0 && strings.HasSuffix(dio, ">") && !strings.Contains(dio[:i], "@") {
		return []string{dio[i:]}, adreseBezZnaka(dio[:i], dio[i:])
	}
	if dio == "" || strings.Count(dio, "@") > 1 {
		return strings.Fields(dio), nil
	}
	return []string{dio}, nil
}

// imeUNavodnicima dijeli „"ime" <adresa>” na ime s navodnicima i adresu sa
// šiljastim zagradama.
func imeUNavodnicima(dio string) (ime, adresa string, ima bool) {
	znakovi := []rune(dio)
	if len(znakovi) == 0 || !jeOtvoreni(znakovi[0]) {
		return "", "", false
	}
	kraj := nadjiZavrsni(znakovi, 0)
	if kraj < 0 {
		return "", "", false
	}
	adresa = strings.TrimSpace(string(znakovi[kraj+1:]))
	ima = strings.HasPrefix(adresa, "<") && strings.HasSuffix(adresa, ">") && strings.Count(adresa, "<") == 1
	return string(znakovi[:kraj+1]), adresa, ima
}

// drugaAdresa javlja je li ime uz adresu i samo adresa (jedna riječ sa znakom
// @), ali drugoga. Program za poštu kao ime zna upisati istu adresu, a dvije
// različite znače da se ne zna kome pismo ide.
func drugaAdresa(ime, adresa string) bool {
	cisto, _ := skiniVanjskeNavodnike(ime)
	return !strings.Contains(cisto, " ") && !strings.EqualFold(cisto, strings.Trim(adresa, "<> "))
}

// reAdresaBezZnaka je riječ koja sliči adresi bez znaka @, npr.
// ana.primjer.hr: poznata domena na kraju i ispred nje bar još jedna točka. Tako
// se titule (dipl.ing), imena (I.Rak) i nazivi (Portal Primjer.hr) ne uzmu za
// krivu adresu.
var reAdresaBezZnaka = regexp.MustCompile(`(?i)^[^\s.]\S*\.\S+\.(hr|com|net|org|eu|info|ba|rs|si|hu|at|de|it|me)$`)

// adreseBezZnaka su riječi ispred adrese u šiljastim zagradama koje sliče
// krivo upisanoj adresi: uzete kao ime, nestale bi bez poruke. Domena te iste
// adrese (voda.hr <info@voda.hr>) i njezin početak smiju biti ime.
func adreseBezZnaka(ime, adresa string) []string {
	var out []string
	adresa = strings.ToLower(strings.Trim(adresa, "<>"))
	for _, rijec := range strings.Fields(ime) {
		rijec = strings.Trim(rijec, `"'()<>„“”‘’`)
		mala := strings.ToLower(rijec)
		ista := strings.HasPrefix(adresa, mala+"@") || strings.HasSuffix(adresa, "@"+mala)
		if reAdresaBezZnaka.MatchString(rijec) && !ista {
			out = append(out, rijec)
		}
	}
	return out
}

// Ispitaj provjeri poslužitelj bez lozinke: je li dostupan, nudi li prijavu
// i koju domenu objavljuje. Vraća opis za administratora.
func Ispitaj(ctx context.Context, p Postavke) (string, error) {
	if !p.Podesena() {
		return "", errors.New("upiši poslužitelj")
	}
	if p.ews() {
		_, z, err := ewsPozoviIzazov(ctx, p, Racun{Korisnik: "-", Lozinka: "-"}, ewsMapaPoslano)
		if z != nil {
			return fmt.Sprintf("Exchange na %s nudi prijavu sustava Windows; domena %s (%s).", p.Posluzitelj, z.NetBIOSDomena(), z.tekst(avDnsDomain)), nil
		}
		if errors.Is(err, ErrPrijava) {
			return fmt.Sprintf("Poslužitelj %s traži prijavu, ali ne NTLM-om; provjeri adresu EWS-a.", p.Posluzitelj), nil
		}
		return "", err
	}
	c, err := spojiBezPrijave(ctx, p)
	if err != nil {
		return "", err
	}
	defer c.Close()
	ok, mehanizmi := c.Extension("AUTH")
	if !ok {
		return fmt.Sprintf("SMTP na %s:%d radi šifrirano, ali ne nudi prijavu lozinkom.", p.Posluzitelj, p.port()), nil
	}
	return fmt.Sprintf("SMTP na %s:%d radi šifrirano; prijava: %s.", p.Posluzitelj, p.port(), mehanizmi), nil
}
