package posta

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
)

// Slanje preko Exchange Web Services (EWS): istim putem kojim šalje
// Outlook, s prijavom sustava Windows (NTLM ili Negotiate). Radi i izvan
// mreže tvrtke, gdje su SMTP portovi zatvoreni, a poslana poruka ostaje u
// mapi Poslano korisnika.

// Nacini slanja
const (
	NacinEWS  = "ews"
	NacinSMTP = "smtp"
)

func (p Postavke) ews() bool {
	return p.Nacin == NacinEWS || strings.HasPrefix(p.Posluzitelj, "https://")
}

// ewsURL: puni URL ili samo poslužitelj, npr. owa.voda.hr
func (p Postavke) ewsURL() string {
	h := strings.TrimSpace(p.Posluzitelj)
	if strings.HasPrefix(h, "https://") || strings.HasPrefix(h, "http://") {
		return h
	}
	return "https://" + h + "/EWS/Exchange.asmx"
}

const ewsOmot = `<?xml version="1.0" encoding="utf-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/" xmlns:t="http://schemas.microsoft.com/exchange/services/2006/types" xmlns:m="http://schemas.microsoft.com/exchange/services/2006/messages">
<soap:Header><t:RequestServerVersion Version="Exchange2013"/></soap:Header>
<soap:Body>%s</soap:Body>
</soap:Envelope>`

// ewsIshod je jedna poruka odgovora EWS-a (…ResponseMessage)
type ewsIshod struct {
	Ishod, Tekst, Kod string
}

type ewsOdgovor struct {
	Poruke []ewsIshod
	Greska string // SOAP fault
}

// citajEWS čita ishode iz odgovora bez obzira na vrstu zahtjeva: svaki
// element s atributom ResponseClass je jedna poruka odgovora
func citajEWS(podaci []byte) (*ewsOdgovor, error) {
	d := xml.NewDecoder(bytes.NewReader(podaci))
	var o ewsOdgovor
	var trenutna *ewsIshod
	polje := ""
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			for _, at := range t.Attr {
				if at.Name.Local == "ResponseClass" {
					o.Poruke = append(o.Poruke, ewsIshod{Ishod: at.Value})
					trenutna = &o.Poruke[len(o.Poruke)-1]
				}
			}
			polje = t.Name.Local
		case xml.CharData:
			v := strings.TrimSpace(string(t))
			switch {
			case v == "":
			case polje == "faultstring":
				o.Greska = v
			case trenutna != nil && polje == "MessageText":
				trenutna.Tekst = v
			case trenutna != nil && polje == "ResponseCode":
				trenutna.Kod = v
			}
		case xml.EndElement:
			polje = ""
		}
	}
	return &o, nil
}

func ewsPozovi(ctx context.Context, p Postavke, r Racun, tijelo string) (*ewsOdgovor, error) {
	o, _, err := ewsPozoviIzazov(ctx, p, r, tijelo)
	return o, err
}

// najvecaDatoteka je najveći privitak koji se preuzima i prosljeđuje, u MB.
// Privitci iznad GranicaVelikogPrivitka (10 MB) ili nepoznate veličine u
// cijelom se programu preuzimaju jedan po jedan.
const (
	najvecaDatoteka        = 50
	GranicaVelikogPrivitka = 10 << 20
)

// granice odgovora poslužitelja: običan (popis, pismo) i s privitkom, koji u
// odgovoru putuje kao base64 i s prijelomima redaka je za 37 % veći od datoteke
const (
	granicaOdgovora      = 4 << 20
	granicaMalogPrivitka = GranicaVelikogPrivitka*4/3*78/76 + 1<<20
	granicaPrivitka      = najvecaDatoteka<<20*4/3*78/76 + 1<<20
)

// redVelikihPrivitaka ograničava preuzimanje velikih privitaka na jedan po
// jedan u cijelom programu.
var redVelikihPrivitaka = make(chan struct{}, 1)

// zauzmiMjestoPrivitka čeka slobodno mjesto za preuzimanje velikog privitka.
// Prekid konteksta (odustajanje ili zatvorena stranica) odmah vraća grešku.
func zauzmiMjestoPrivitka(ctx context.Context) (func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case redVelikihPrivitaka <- struct{}{}:
		return func() { <-redVelikihPrivitaka }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

const maxZapamcenihVelicina = 2048

type spremnikVelicina struct {
	mu   sync.Mutex
	poID map[string]int
	red  []string
}

var velicinePrivitaka = &spremnikVelicina{poID: map[string]int{}}

func (s *spremnikVelicina) zapamti(privitci []PrivitakPisma) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range privitci {
		if p.ID == "" || p.Velicina <= 0 {
			continue
		}
		s.upisi(p.ID, p.Velicina)
	}
}

func (s *spremnikVelicina) upisi(id string, velicina int) {
	if _, ima := s.poID[id]; !ima {
		if len(s.red) >= maxZapamcenihVelicina {
			delete(s.poID, s.red[0])
			s.red = s.red[1:]
		}
		s.red = append(s.red, id)
	}
	s.poID[id] = velicina
}

func (s *spremnikVelicina) velicina(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.poID[id]
}

// errPrevelikOdgovor: poslužitelj je poslao više od granice, a ostatak se ne čita
var errPrevelikOdgovor = errors.New("pismo ili popis je prevelik za prikaz ovdje. Otvori ga u Outlooku")

// errPrekinutOdgovor: poslužitelj je zahtjev primio, a odgovor nije stigao cijel
var errPrekinutOdgovor = errors.New("odgovor poslužitelja pošte nije stigao do kraja, jer je veza prekinuta ili prespora. Pokušaj ponovno")

// procitajOdgovor čita cijelo tijelo odgovora. Odrezan odgovor je greška, a ne
// kraći odgovor.
func procitajOdgovor(r io.Reader, granica int64) ([]byte, error) {
	podaci, err := io.ReadAll(io.LimitReader(r, granica+1))
	if err != nil {
		return nil, errPrekinutOdgovor
	}
	if int64(len(podaci)) > granica {
		return nil, errPrevelikOdgovor
	}
	return podaci, nil
}

// greskaStatusa je greška za odgovor koji nije pročitan, po HTTP statusu
func greskaStatusa(p Postavke, res *http.Response) error {
	if res.StatusCode == http.StatusRequestEntityTooLarge {
		return errors.New("poslužitelj pošte ne prima tako veliko pismo. Pošalji ga s manjim privitcima")
	}
	err := fmt.Errorf("poslužitelj %s je odgovorio %s", p.Posluzitelj, res.Status)
	if res.StatusCode == http.StatusBadGateway || res.StatusCode == http.StatusGatewayTimeout {
		return errPosrednik{err}
	}
	return err
}

// errBezOdgovora: na zahtjev nije stigao nikakav odgovor
type errBezOdgovora struct{ error }

func (e errBezOdgovora) Unwrap() error { return e.error }

// errPosrednik: odgovorio je posrednik ispred poslužitelja, koji od njega nije
// dobio odgovor, a zahtjev mu je možda predao
type errPosrednik struct{ error }

// ewsPozoviSirovo vraća cijelo tijelo odgovora (za FindItem, GetItem…), do
// zadane granice
func ewsPozoviSirovo(ctx context.Context, p Postavke, r Racun, tijelo string, granica int64) ([]byte, error) {
	_, _, podaci, err := ewsRazgovor(ctx, p, r, tijelo, granica)
	return podaci, err
}

// ewsPozoviIzazov vraća i NTLM izazov poslužitelja, iz kojeg se čita domena
func ewsPozoviIzazov(ctx context.Context, p Postavke, r Racun, tijelo string) (*ewsOdgovor, *ntlmIzazov, error) {
	o, z, _, err := ewsRazgovor(ctx, p, r, tijelo, granicaOdgovora)
	return o, z, err
}

func ewsRazgovor(ctx context.Context, p Postavke, r Racun, tijelo string, granica int64) (*ewsOdgovor, *ntlmIzazov, []byte, error) {
	c := p.ewsKlijentZa(r)
	if p.SvjezaVeza {
		defer c.CloseIdleConnections()
	}
	omot := []byte(fmt.Sprintf(ewsOmot, tijelo))
	var res *http.Response
	var z *ntlmIzazov
	var err error
	if p.DopustiBasic {
		// samo probni poslužitelj u testovima
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, p.ewsURL(), bytes.NewReader(omot))
		req.Header.Set("Content-Type", "text/xml; charset=utf-8")
		req.SetBasicAuth(r.Korisnik, r.Lozinka)
		res, err = c.Do(req)
	} else {
		res, z, err = ntlmDo(ctx, c, p.ewsURL(), "text/xml; charset=utf-8", omot, r)
	}
	if err != nil {
		return nil, z, nil, errBezOdgovora{fmt.Errorf("poslužitelj %s nije dostupan: %w", p.Posluzitelj, err)}
	}
	defer res.Body.Close()
	podaci, errCitanja := procitajOdgovor(res.Body, granica)
	if res.StatusCode == http.StatusUnauthorized {
		p.zaboraviEWSKlijent(r, c)
		return nil, z, nil, ErrPrijava
	}
	if errCitanja != nil {
		return nil, z, nil, errCitanja
	}
	o, err := citajEWS(podaci)
	if err != nil || (res.StatusCode != http.StatusOK && o.Greska == "") {
		return nil, z, podaci, greskaStatusa(p, res)
	}
	if o.Greska != "" {
		return nil, z, podaci, fmt.Errorf("Exchange: %s", o.Greska)
	}
	return o, z, podaci, nil
}

const ewsMapaPoslano = `<m:GetFolder><m:FolderShape><t:BaseShape>IdOnly</t:BaseShape></m:FolderShape><m:FolderIds><t:DistinguishedFolderId Id="sentitems"/></m:FolderIds></m:GetFolder>`

// ewsPrijavi se prijavi bez slanja i vrati ime kojim je prijava prošla:
// upisano, ili DOMENA\korisnik s domenom koju poslužitelj sam objavi
func ewsPrijavi(ctx context.Context, p Postavke, r Racun) (string, error) {
	err := ewsProvjeri(ctx, p, r)
	if err == nil {
		return r.Korisnik, nil
	}
	if !errors.Is(err, ErrPrijava) {
		return "", err
	}
	_, z, _ := ewsPozoviIzazov(ctx, p, Racun{Korisnik: "-", Lozinka: "-"}, ewsMapaPoslano)
	drugo := ntlmDrugoIme(r.Korisnik, z)
	if drugo == "" {
		return "", err
	}
	if err := ewsProvjeri(ctx, p, Racun{Korisnik: drugo, Lozinka: r.Lozinka}); err != nil {
		return "", err
	}
	return drugo, nil
}

// ewsProvjeri se prijavi i pročita mapu Poslano, bez slanja
func ewsProvjeri(ctx context.Context, p Postavke, r Racun) error {
	o, err := ewsPozovi(ctx, p, r, `<m:GetFolder><m:FolderShape><t:BaseShape>IdOnly</t:BaseShape></m:FolderShape><m:FolderIds><t:DistinguishedFolderId Id="sentitems"/></m:FolderIds></m:GetFolder>`)
	if err != nil {
		return err
	}
	if len(o.Poruke) == 0 || o.Poruke[0].Ishod != "Success" {
		if len(o.Poruke) > 0 {
			return fmt.Errorf("Exchange: %s", o.Poruke[0].Tekst)
		}
		return errors.New("Exchange nije potvrdio prijavu")
	}
	return nil
}

// ewsSlanje je zahtjev CreateItem za jednu poruku: s kopijom u Poslano
// (SendAndSaveCopy) ili, za poruku BezKopije, samo slanje (SendOnly, bez
// mape za spremanje)
func ewsSlanje(m Poruka) string {
	mimeB64 := base64.StdEncoding.EncodeToString(Sastavi(m))
	var b bytes.Buffer
	if m.BezKopije {
		b.WriteString(`<m:CreateItem MessageDisposition="SendOnly">`)
	} else {
		b.WriteString(`<m:CreateItem MessageDisposition="SendAndSaveCopy"><m:SavedItemFolderId><t:DistinguishedFolderId Id="sentitems"/></m:SavedItemFolderId>`)
	}
	b.WriteString(`<m:Items><t:Message><t:MimeContent CharacterSet="UTF-8">`)
	b.WriteString(mimeB64)
	b.WriteString(`</t:MimeContent></t:Message></m:Items></m:CreateItem>`)
	return b.String()
}

// ErrNeZnaSeJeLiPoslano: pismo je predano poslužitelju, a veza je pukla prije
// njegove potvrde. Ponovno slanje moglo bi ga poslati dvaput.
var ErrNeZnaSeJeLiPoslano = errors.New("ne zna se je li pismo otišlo, jer je veza prekinuta prije potvrde poslužitelja. " +
	"Prije ponovnog slanja pitaj primatelja je li ga dobio")

// ewsPredaj šalje jedno pismo. Kad je zahtjev predan, a odgovora nema, nije
// stigao cijel ili ga je dao samo posrednik, greška je ErrNeZnaSeJeLiPoslano.
func ewsPredaj(ctx context.Context, p Postavke, r Racun, m Poruka) (*ewsOdgovor, error) {
	var predano atomic.Bool // javlja se iz veze, i nakon što poziv odustane
	o, err := ewsPozovi(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		// prijava ide u više zahtjeva: vrijedi samo zadnji, jer su prethodni odbijeni
		GetConn:      func(string) { predano.Store(false) },
		WroteRequest: func(i httptrace.WroteRequestInfo) { predano.Store(i.Err == nil) },
	}), p, r, ewsSlanje(m))
	if bezPotvrde(err, predano.Load()) {
		log.Printf("e-pošta: slanje bez potvrde poslužitelja: %v", err)
		err = ErrNeZnaSeJeLiPoslano
	}
	return o, err
}

// bezPotvrde javlja da se po grešci slanja ne zna je li pismo primljeno. Kad
// odgovor stigne, zna se, i ako je stigao prije kraja slanja (npr. kriva
// lozinka uz velik privitak); predano se zato gleda samo kad ga nema.
func bezPotvrde(err error, predano bool) bool {
	var rano errBezTijela
	var bezOdgovora errBezOdgovora
	var posrednik errPosrednik
	if errors.As(err, &bezOdgovora) {
		return predano && !errors.As(err, &rano)
	}
	return errors.Is(err, errPrekinutOdgovor) || errors.As(err, &posrednik)
}

// ewsPosalji šalje svaku poruku zasebno i sprema kopiju u Poslano (osim
// poruke BezKopije)
func ewsPosalji(ctx context.Context, p Postavke, r Racun, poruke []Poruka, javi func(i int, err error)) ([]error, error) {
	greske := make([]error, len(poruke))
	for i, m := range poruke {
		o, err := ewsPredaj(ctx, p, r, m)
		switch {
		case err != nil && i == 0 && !errors.Is(err, ErrNeZnaSeJeLiPoslano):
			return nil, err // veza ili prijava: nije poslano ništa
		case err != nil:
			greske[i] = err
		default:
			greske[i] = o.odbijeno()
		}
		javi(i, greske[i])
	}
	return greske, nil
}

// odbijeno je razlog zbog kojeg Exchange nije primio pismo; nil kad jest
func (o *ewsOdgovor) odbijeno() error {
	switch {
	case len(o.Poruke) > 0 && o.Poruke[0].Ishod == "Success":
		return nil
	case len(o.Poruke) > 0 && o.Poruke[0].Tekst != "":
		return errors.New(o.Poruke[0].Tekst)
	}
	return errors.New("Exchange nije potvrdio slanje")
}
