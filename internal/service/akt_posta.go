package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/posta"
	"gocop/internal/repository"
)

// Slanje ovjerenog akta primateljima "na znanje" preko poslužitelja e-pošte
// tvrtke (Exchange), s adrese i računa prijavljenog korisnika. Šalje se tek
// kad je akt ovjeren: privitak je sken s potpisom i žigom kad postoji, inače
// PDF koji program izradi s elektroničkom ovjerom.

// SmijeSlati javlja smije li korisnik slati ovjereni akt: tko akt smije
// ovjeriti i Centar obrane od poplava sektora akta (voditelj centra, njegov
// zamjenik i dežurni operater), dok mu dužnost vrijedi (Odluke
// (11. 10. 2026.))
func (s *AktService) SmijeSlati(perms *models.UserPermissions, u *models.User, a *models.Akt) bool {
	if perms == nil || u == nil || a == nil {
		return false
	}
	return s.SmijeOvjeriti(perms, a) || SmijeSastaviti(perms, a)
}

// SetPosta daje servisu zadane postavke poslužitelja e-pošte iz gocop.toml;
// postavke spremljene u programu (Administracija) imaju prednost
func (s *AktService) SetPosta(p posta.Postavke) { s.posta = p }

// Posta vraća važeće postavke poslužitelja: iz baze ako su spremljene, inače zadane
func (s *AktService) Posta(ctx context.Context) posta.Postavke {
	p, err := s.procitajPostu(ctx)
	if err != nil {
		return s.posta
	}
	return p
}

// procitajPostu čita važeće postavke poslužitelja i javlja grešku kad se
// spremljene postavke u bazi ne daju pročitati
func (s *AktService) procitajPostu(ctx context.Context) (posta.Postavke, error) {
	v, err := s.repo.GetPostavka(ctx, repository.PostavkaPosta)
	if err != nil {
		return posta.Postavke{}, err
	}
	if v == "" {
		return s.posta, nil
	}
	var p posta.Postavke
	if err := json.Unmarshal([]byte(v), &p); err != nil {
		return posta.Postavke{}, err
	}
	p.TLS, p.DopustiBasic, p.Istek = s.posta.TLS, s.posta.DopustiBasic, s.posta.Istek
	return p, nil
}

// PostaSpremljena javlja jesu li postavke spremljene u programu (a ne samo u datoteci)
func (s *AktService) PostaSpremljena(ctx context.Context) bool {
	v, _ := s.repo.GetPostavka(ctx, repository.PostavkaPosta)
	return v != ""
}

// SpremiPostu sprema postavke poslužitelja; smije samo administrator
func (s *AktService) SpremiPostu(ctx context.Context, perms *models.UserPermissions, p posta.Postavke) error {
	if perms == nil || !perms.IsGlobalAdmin {
		return ErrUnauthorized
	}
	p.Posluzitelj = strings.TrimSpace(p.Posluzitelj)
	p.Domena = strings.TrimSpace(p.Domena)
	if p.Nacin != posta.NacinSMTP {
		p.Nacin = posta.NacinEWS
	}
	if p.Sigurnost != posta.TLS {
		p.Sigurnost = posta.STARTTLS
	}
	if p.Port < 0 || p.Port > 65535 {
		return fmt.Errorf("port mora biti između 1 i 65535")
	}
	b, err := json.Marshal(struct {
		Nacin, Posluzitelj, Sigurnost, Domena string
		Port                                  int
	}{p.Nacin, p.Posluzitelj, p.Sigurnost, p.Domena, p.Port})
	if err != nil {
		return err
	}
	return s.repo.SavePostavka(ctx, repository.PostavkaPosta, string(b))
}

// PostaPodesena javlja je li slanje e-poštom uključeno
func (s *AktService) PostaPodesena(ctx context.Context) bool { return s.Posta(ctx).Podesena() }

// PostaSpremaPoslano javlja ostaje li poslana poruka u korisnikovoj mapi Poslano (EWS)
func (s *AktService) PostaSpremaPoslano(ctx context.Context) bool {
	return s.Posta(ctx).SpremaPoslano()
}

// PostaDomena je domena sustava Windows za prijavu
func (s *AktService) PostaDomena(ctx context.Context) string { return s.Posta(ctx).Domena }

// PostaPosluzitelj je naziv poslužitelja, za prikaz
func (s *AktService) PostaPosluzitelj(ctx context.Context) string { return s.Posta(ctx).Posluzitelj }

func (s *AktService) kljucPoste() []byte {
	if len(s.kljuc) == 0 {
		return nil
	}
	return posta.Kljuc(s.kljuc.Seed())
}

// RacunPoste vraća korisničko ime i vrijeme zadnje promjene lozinke; prazno
// kad lozinka nije upisana ili više ne vrijedi (vazeciRacunPoste)
func (s *AktService) RacunPoste(ctx context.Context, userID string) (string, time.Time) {
	r, _, err := s.vazeciRacunPoste(ctx, userID) // razlog brisanja se ovdje ne javlja: lozinke jednostavno nema
	if err != nil || r == nil {
		return "", time.Time{}
	}
	return r.Korisnik, r.UpdatedAt
}

// otisakLozinkeRacuna je otisak sažetka lozinke računa u goCOP-u koji stoji
// uz spremljenu lozinku sandučića: HMAC ključem izvedenim iz ključa čvora,
// kao otisak lozinke kod zapamćenih računala. Sažetak se ne sprema dvaput,
// a bez ključa čvora otisak se ne da ni izračunati ni podmetnuti.
func (s *AktService) otisakLozinkeRacuna(sazetak string) []byte {
	if len(s.kljuc) == 0 || sazetak == "" {
		return nil
	}
	k := sha256.Sum256(append([]byte("goCOP otisak lozinke računa uz sandučić\x00"), s.kljuc.Seed()...))
	m := hmac.New(sha256.New, k[:])
	m.Write([]byte(sazetak))
	return m.Sum(nil)[:16]
}

// vazeciRacunPoste čita spremljeni račun e-pošte i provjerava da je
// lozinka računa ista kao kad je spremljen. Lozinku računa smiju postaviti i
// drugi (poništenje, administrator u obrascu), a nova razmjenom stiže na sve
// čvorove; tko je zna, ne smije njome otvoriti i tuđu poštu na poslužitelju
// tvrtke. Isto tako lozinka ide samo poslužitelju e-pošte za koji je
// spremljena: postavke poslužitelja mijenja administrator za cijelu mrežu,
// a lozinke drugih ljudi ne smiju time otići na drugi poslužitelj. Kad nešto
// od toga ne vrijedi (i kod zapisa bez otiska lozinke), zapis se briše i
// vraća se nil uz razlog: osoba lozinku e-pošte upiše ponovno.
func (s *AktService) vazeciRacunPoste(ctx context.Context, userID string) (*repository.RacunPoste, string, error) {
	r, err := s.repo.GetRacunPoste(ctx, userID)
	if err != nil || r == nil {
		return nil, "", err
	}
	razlog, err := s.razlogBrisanjaRacuna(ctx, r)
	if err != nil {
		return nil, "", err
	}
	if razlog == "" {
		return r, "", nil
	}
	if _, err := s.repo.DeleteRacunPoste(ctx, userID); err != nil {
		return nil, "", err
	}
	log.Printf("e-pošta: spremljena lozinka sandučića računa %s obrisana je: %s", userID, razlog)
	return nil, razlog, nil
}

// Razlozi zbog kojih spremljena lozinka e-pošte više ne vrijedi
const (
	razlogLozinkaRacuna = "lozinka računa u goCOP-u promijenjena je ili poništena otkad je spremljena"
	razlogPosluzitelj   = "poslužitelj e-pošte promijenjen je otkad je lozinka spremljena"
)

// razlogBrisanjaRacuna kaže zašto spremljena lozinka e-pošte više ne
// vrijedi; prazno kad vrijedi. Greška čitanja postavki poslužitelja vraća
// se bez brisanja lozinke.
func (s *AktService) razlogBrisanjaRacuna(ctx context.Context, r *repository.RacunPoste) (string, error) {
	ot := s.otisakLozinkeRacuna(r.SazetakLozinke)
	if len(ot) == 0 || !hmac.Equal(ot, r.OtisakLozinke) {
		return razlogLozinkaRacuna, nil
	}
	return s.razlogPosluzitelja(ctx, r)
}

// razlogPosluzitelja: lozinka vrijedi za poslužitelj za koji je spremljena;
// dok pošta nije podešena, lozinka se nikamo ne šalje. Zapis bez otiska
// poslužitelja ne vrijedi: zapise iz ranijih izdanja veže
// PopuniOtiskeSanducica pri pokretanju čvora. Kad se postavke pošte u bazi
// ne daju pročitati, vraća grešku da se lozinka ne bi obrisala po zadanom
// poslužitelju iz datoteke.
func (s *AktService) razlogPosluzitelja(ctx context.Context, r *repository.RacunPoste) (string, error) {
	pp, err := s.procitajPostu(ctx)
	if err != nil {
		return "", err
	}
	sada := pp.Otisak()
	if sada == "" || r.Posluzitelj == sada {
		return "", nil
	}
	return razlogPosluzitelj, nil
}

// ZaboraviSanducic briše spremljenu lozinku sandučića osobe s ovog čvora
// kad joj je lozinku računa postavio netko drugi
// (UserService.SetBrisanjeSanducica); javlja je li je bilo
func (s *AktService) ZaboraviSanducic(ctx context.Context, userID string) (bool, error) {
	if s == nil {
		return false, nil
	}
	return s.repo.DeleteRacunPoste(ctx, userID)
}

// PopuniOtiskeSanducica daje otisak lozinke računa lozinkama sandučića
// spremljenima prije nego što je otisak postojao. Zove se jednom pri
// pokretanju čvora, prije prve uporabe: tada je trenutni sažetak lozinke
// najbliži onome uz koji je lozinka e-pošte spremljena, a zapis kojem je
// lozinka računa poslije mijenjana (knjiga verzija) briše se
// (AktiRepository.PopuniOtiskeRacunaPoste). Zatim briše lozinke sandučića
// kojima se lozinka računa u međuvremenu promijenila (i razmjenom s drugog
// čvora), da ne čekaju u bazi i sigurnosnim kopijama prvu sljedeću uporabu.
// Prije toga lozinke spremljene prije nego što je program pamtio poslužitelj
// veže uz poslužitelj upisan pri pokretanju (vezaniUzPosluzitelj). Bez
// ključa čvora otiske lozinke računa ne dodaje.
func (s *AktService) PopuniOtiskeSanducica(ctx context.Context) error {
	if err := s.vezaniUzPosluzitelj(ctx); err != nil {
		return err
	}
	if len(s.kljuc) == 0 {
		return nil
	}
	if err := s.popuniOtiskeLozinke(ctx); err != nil {
		return err
	}
	return s.obrisiNevaljaneSanducike(ctx)
}

// PripremiSpremljeneLozinke se zove jednom pri pokretanju čvora, prije prve
// uporabe: lozinke sandučića i račun za slanje PIN-a iz ranijih izdanja
// vežu se uz poslužitelj e-pošte upisan sad, a lozinke sandučića dobiju
// otisak lozinke računa (PopuniOtiskeSanducica, VeziPosiljateljaOtprije)
func PripremiSpremljeneLozinke(ctx context.Context, akti *AktService, dk *DrugiKorak) error {
	return errors.Join(akti.PopuniOtiskeSanducica(ctx), dk.VeziPosiljateljaOtprije(ctx))
}

// popuniOtiskeLozinke daje otisak lozinke računa lozinkama sandučića
// spremljenima prije otiska (AktiRepository.PopuniOtiskeRacunaPoste)
func (s *AktService) popuniOtiskeLozinke(ctx context.Context) error {
	popunjeno, obrisano, err := s.repo.PopuniOtiskeRacunaPoste(ctx, s.otisakLozinkeRacuna)
	if popunjeno > 0 || obrisano > 0 {
		log.Printf("e-pošta: otisak lozinke računa dodan je uz %d spremljenih lozinki sandučića; %d je obrisano jer se lozinka računa mijenjala otkad su upisane", popunjeno, obrisano)
	}
	return err
}

// obrisiNevaljaneSanducike briše spremljene lozinke sandučića koje više ne
// vrijede (vazeciRacunPoste), bez ikakve uporabe
func (s *AktService) obrisiNevaljaneSanducike(ctx context.Context) error {
	ids, err := s.repo.KorisniciSRacunomPoste(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		// vazeciRacunPoste briše zapis koji ne vrijedi i to zapiše u dnevnik
		if _, _, err := s.vazeciRacunPoste(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// vezaniUzPosluzitelj veže lozinke sandučića iz ranijih izdanja, spremljene
// prije nego što je program pamtio poslužitelj, uz poslužitelj koji je
// upisan pri pokretanju čvora, prije nego što se postavke mogu promijeniti.
// Kad pošta tada nije podešena, takve se lozinke brišu: ne zna se za koji su
// poslužitelj upisane.
func (s *AktService) vezaniUzPosluzitelj(ctx context.Context) error {
	sada := s.Posta(ctx).Otisak()
	vezano, obrisano, err := s.repo.VeziRacunePostePosluzitelju(ctx, sada)
	if vezano > 0 || obrisano > 0 {
		log.Printf("e-pošta: %d spremljenih lozinki sandučića vezano je uz upisani poslužitelj e-pošte; %d je obrisano jer poslužitelj nije podešen", vezano, obrisano)
	}
	return err
}

// SpremiRacunPoste provjeri prijavu na poslužitelju i spremi lozinku
// šifrirano. Kad poslužitelj odbije lozinku, ne sprema se ništa; kad nije
// dostupan (npr. izvan mreže tvrtke), sprema se uz upozorenje.
func (s *AktService) SpremiRacunPoste(ctx context.Context, u *models.User, korisnik, lozinka string) (string, error) {
	korisnik = strings.TrimSpace(korisnik)
	if korisnik == "" {
		korisnik = u.Email
	}
	if korisnik == "" || lozinka == "" {
		return "", fmt.Errorf("upiši korisničko ime i lozinku")
	}
	k := s.kljucPoste()
	if k == nil {
		return "", fmt.Errorf("ključ čvora nije učitan; lozinka se ne može sigurno spremiti")
	}
	pp := s.Posta(ctx)
	// lozinka se veže uz poslužitelj, pa se bez njega ne sprema
	if !pp.Podesena() {
		return "", fmt.Errorf("poslužitelj e-pošte nije podešen, pa se lozinka ne sprema; administrator ga upisuje u Administraciji › E-pošta")
	}
	korisnik, upozorenje, err := provjeriPrijavuPoste(ctx, pp, korisnik, lozinka)
	if err != nil {
		return "", err
	}
	provjerena := upozorenje == ""
	// uz lozinku ide otisak trenutne lozinke računa (vazeciRacunPoste)
	sazetak, err := s.repo.SazetakLozinkeRacuna(ctx, u.ID.String())
	if err == nil && sazetak == "" {
		err = ErrUserNotFound
	}
	var z []byte
	if err == nil {
		z, err = posta.Zakljucaj(k, lozinka)
	}
	if err == nil {
		err = s.repo.SaveRacunPoste(ctx, &repository.RacunPoste{UserID: u.ID.String(), Korisnik: korisnik, Lozinka: z,
			OtisakLozinke: s.otisakLozinkeRacuna(sazetak), Posluzitelj: pp.Otisak()})
	}
	if err != nil && provjerena {
		return "", nakonPrijave{err}
	}
	if err != nil {
		return "", err
	}
	return upozorenje, nil
}

// provjeriPrijavuPoste prijavi osobu na poslužitelj novom vezom, kao
// pošiljatelja PIN-a: upisanim imenom, pa DOMENA\korisnik, i vrati ime koje
// je prošlo. Kad poslužitelj odbije lozinku, vraća grešku; kad nije dostupan
// (npr. izvan mreže tvrtke), vraća upozorenje, a lozinka se sprema.
func provjeriPrijavuPoste(ctx context.Context, pp posta.Postavke, korisnik, lozinka string) (string, string, error) {
	pp.SvjezaVeza = true
	var err error
	var pokusano []string
	for _, ime := range pp.Imena(korisnik) {
		var proslo string
		proslo, err = posta.Prijavi(ctx, pp, posta.Racun{Korisnik: ime, Lozinka: lozinka})
		pokusano = append(pokusano, ime)
		if err == nil {
			return proslo, "", nil
		}
		if !errors.Is(err, posta.ErrPrijava) {
			break
		}
	}
	if errors.Is(err, posta.ErrPrijava) {
		return "", "", fmt.Errorf("poslužitelj %s je odbio korisničko ime ili lozinku (pokušano: %s, i s domenom poslužitelja); ništa nije spremljeno. Provjeri lozinku prijavom na https://%s u pregledniku; više krivih pokušaja zaključava račun", pp.Posluzitelj, strings.Join(pokusano, ", "), pp.Posluzitelj)
	}
	return korisnik, "Lozinka je spremljena, ali prijava nije provjerena: " + err.Error(), nil
}

// ObrisiRacunPoste briše spremljenu lozinku s ovog čvora
func (s *AktService) ObrisiRacunPoste(ctx context.Context, u *models.User) error {
	_, err := s.repo.DeleteRacunPoste(ctx, u.ID.String())
	return err
}

// ObavijestiSanducima šalje istu obavijest svakoj osobi koja je na ovom
// čvoru spremila lozinku sandučića, s njezina računa na njezinu adresu, npr.
// da na disku računala ostaje malo mjesta (Odluke (15. 10. 2026.)). Ničija
// lozinka tako ne šalje poštu drugome. Isključeni računi i računi bez adrese
// preskaču se. Vraća koliko je poruka poslano i greške onih kojima nije.
func (s *AktService) ObavijestiSanducima(ctx context.Context, predmet, tekst string) (int, error) {
	pp := s.Posta(ctx)
	if !pp.Podesena() {
		return 0, nil
	}
	ids, err := s.repo.KorisniciSRacunomPoste(ctx)
	if err != nil {
		return 0, err
	}
	poslano := 0
	var greske []error
	for _, id := range ids {
		ok, err := s.obavijestiSebe(ctx, pp, id, posta.Poruka{Predmet: predmet, Tekst: tekst})
		if err != nil {
			greske = append(greske, err)
		}
		if ok {
			poslano++
		}
	}
	return poslano, errors.Join(greske...)
}

// obavijestiSebe šalje poruku osobi s njezina računa na njezinu adresu;
// ok=false kad je preskočena ili poruka nije prošla. Kopija ne ostaje u
// mapi Poslano: poruka ionako stiže u ulaznu poštu.
func (s *AktService) obavijestiSebe(ctx context.Context, pp posta.Postavke, id string, m posta.Poruka) (bool, error) {
	u, err := s.primateljObavijesti(id)
	if err != nil || u == nil {
		return false, err
	}
	r, err := s.racunKorisnika(ctx, u)
	if errors.Is(err, ErrNemaLozinkePoste) {
		return false, nil
	}
	if err == nil {
		m.Od = mail.Address{Name: u.FullName, Address: u.Email}
		m.Za, m.BezKopije = m.Od, true
		err = posaljiJednu(ctx, pp, r, m)
	}
	if err != nil {
		return false, fmt.Errorf("%s: %w", u.Username, err)
	}
	return true, nil
}

// primateljObavijesti je račun sa spremljenim sandučićem; nil kad je
// isključen ili nema adrese e-pošte
func (s *AktService) primateljObavijesti(id string) (*models.User, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	u, err := s.users.GetUserByID(uid)
	if err != nil || u == nil || !u.IsActive || strings.TrimSpace(u.Email) == "" {
		return nil, err
	}
	return u, nil
}

// posaljiJednu predaje jednu poruku; greška je i kad je poslužitelj odbije
func posaljiJednu(ctx context.Context, pp posta.Postavke, r posta.Racun, m posta.Poruka) error {
	greske, err := posta.Posalji(ctx, pp, r, []posta.Poruka{m})
	if err == nil && len(greske) > 0 {
		err = greske[0]
	}
	return err
}

// Poništen akt i akt čiji elektronički potpis ne vrijedi ne šalju se, ni
// probno (Odluke (6. 11. 2026.)). Akt bez potpisa (stari akti) i dalje se šalje.
var (
	ErrPonistenSeNeSalje = errors.New("akt je poništen i više se ne šalje; ako treba ispravak, izdaje se novi akt")
	ErrPotpisNeVrijedi   = errors.New("akt se ne može poslati jer elektronički potpis ne vrijedi; prvo treba provjeriti akt")
)

// ZabranaSlanja javlja zašto se akt ne smije slati, ili nil kad smije
func ZabranaSlanja(a *models.Akt) error {
	if !a.Ovjeren() {
		return errors.New("akt se šalje tek kad je ovjeren")
	}
	if a.Storniran() {
		return ErrPonistenSeNeSalje
	}
	if ProvjeriPotpis(a) == PotpisNeVrijedi {
		return ErrPotpisNeVrijedi
	}
	return nil
}

// Adresat je jedna adresa primatelja "na znanje"
type Adresat struct {
	Naziv, Skupina, Adresa string
	// Zadnje je zadnje uspjelo slanje na ovu adresu, a dok nijedno nije
	// uspjelo, zadnji pokušaj (slanjeNaAdresu)
	Zadnje *models.SlanjeAkta
}

// Poslano javlja je li akt na ovu adresu već stigao do poslužitelja
func (a Adresat) Poslano() bool { return a.Zadnje != nil && a.Zadnje.Uspjelo }

// BezPotvrde javlja da se za zadnje pismo na ovu adresu ne zna je li otišlo
func (a Adresat) BezPotvrde() bool { return a.Zadnje != nil && a.Zadnje.BezPotvrde() }

// ErrZapisiSlanjaNeCitaju: zapisi dosadašnjih slanja akta ne daju se
// pročitati, pa se ne zna kome je akt već stigao; tada se akt ne šalje, da
// primatelji ne dobiju isto pismo dvaput
var ErrZapisiSlanjaNeCitaju = errors.New("zapisi dosadašnjih slanja ovog akta sada se ne mogu pročitati, pa se ne zna kome je akt već stigao. Akt zato nije poslan. Pokušaj ponovno za koji trenutak")

// ErrSlanjeUTijeku: isti akt se s ovog računala upravo šalje; drugo slanje
// čeka da prvo završi, da primatelji ne dobiju isto pismo dvaput
var ErrSlanjeUTijeku = errors.New("akt se upravo šalje s ovog računala. Pričekaj da slanje završi pa osvježi stranicu: ondje piše kome je akt stigao")

// rokSlanjaAkta je najdulje trajanje slanja akta. Slanje ne ovisi o vezi s
// preglednikom: kad ona pukne ili preglednik odustane, pisma i zapisi o
// njima ipak se dovrše.
var rokSlanjaAkta = 10 * time.Minute

// AdresatiAkta vraća adrese primatelja "na znanje" sa stanjem slanja, i
// primatelje bez adrese. Kad se zapisi slanja ne daju pročitati, vraća
// ErrZapisiSlanjaNeCitaju: bez njih stranica ne bi znala kome je akt već
// stigao.
func (s *AktService) AdresatiAkta(ctx context.Context, a *models.Akt) ([]Adresat, []models.AktPrimatelj, []models.SlanjeAkta, error) {
	slanja, err := s.repo.ListSlanja(ctx, a.ID)
	if err != nil {
		log.Printf("akt %s: zapisi slanja nisu pročitani: %v", a.Oznaka(), err)
		return nil, nil, nil, ErrZapisiSlanjaNeCitaju
	}
	var out []Adresat
	var bez []models.AktPrimatelj
	vidjeno := map[string]bool{}
	for _, p := range a.Primatelji {
		adrese := posta.Adrese(p.Email)
		if len(adrese) == 0 {
			bez = append(bez, p)
			continue
		}
		for _, adr := range adrese {
			if vidjeno[adr] {
				continue
			}
			vidjeno[adr] = true
			out = append(out, Adresat{Naziv: p.Naziv, Skupina: p.Skupina, Adresa: adr, Zadnje: slanjeNaAdresu(slanja, adr)})
		}
	}
	return out, bez, slanja, nil
}

// slanjeNaAdresu je slanje po kojem se zna je li akt stigao na adresu:
// zadnje uspjelo, a kad nijedno nije uspjelo, zadnji pokušaj. Pismo koje je
// stiglo ne poništava kasniji neuspio pokušaj. Slanja su redom po vremenu.
func slanjeNaAdresu(slanja []models.SlanjeAkta, adresa string) *models.SlanjeAkta {
	var x *models.SlanjeAkta
	for i := range slanja {
		if slanja[i].Adresa == adresa && (x == nil || !x.Uspjelo || slanja[i].Uspjelo) {
			x = &slanja[i]
		}
	}
	return x
}

// PorukaAkta je predmet, tekst i privitak poruke kojom se akt šalje
type PorukaAkta struct {
	Predmet, Tekst, ImeDatoteke string
	PDF                         []byte // PDF ovjerenog akta koji program izradi; sken ima prednost kad postoji
	GreskaPDF                   error  // greška slaganja crteža (npr. nečitljiv žig); vrijedi samo kad akt nema izvornik
}

// IshodSlanja kaže koliko je adresa primilo akt i koje nisu
type IshodSlanja struct {
	Poslano int
	Greske  []string // "adresa: razlog"
	Kopija  bool     // kopija je stigla pošiljatelju
	// Nepotvrdjeno su adrese za koje se ne zna je li pismo otišlo; nisu u Greske
	Nepotvrdjeno []string
	// KopijaNepotvrdjena: isto za kopiju pošiljatelju
	KopijaNepotvrdjena bool
}

// PosaljiNaZnanje šalje izvornik akta odabranim adresama s popisa "na znanje"
// dodatne su adrese koje nisu na popisu "na znanje", upisane pri slanju.
// Slanje se dovrši i kad veza s preglednikom pukne, a zapis o svakom pismu
// sprema se čim je pismo predano (predajPisma). Isti akt se s ovog računala
// ne šalje dvaput u isto vrijeme (ErrSlanjeUTijeku).
func (s *AktService) PosaljiNaZnanje(ctx context.Context, perms *models.UserPermissions, u *models.User, id string, adrese, dodatne []string, kopijaMeni bool, poruka PorukaAkta) (*IshodSlanja, error) {
	a, err := s.aktZaSlanje(ctx, perms, u, id)
	if err != nil {
		return nil, err
	}
	pp := s.Posta(ctx)
	if !pp.Podesena() {
		return nil, fmt.Errorf("slanje e-poštom nije uključeno: administrator upisuje poslužitelj u Administraciji › E-pošta")
	}
	if u.Email == "" {
		return nil, fmt.Errorf("u tvom profilu nema adrese e-pošte; s nje se akt šalje")
	}
	racun, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return nil, err
	}
	pdf, err := s.privitakAkta(ctx, a.ID, poruka.PDF, poruka.GreskaPDF)
	if err != nil {
		return nil, err
	}
	// šalje se samo na adrese s popisa "na znanje"
	svi, _, _, err := s.AdresatiAkta(ctx, a)
	if err != nil {
		return nil, err
	}
	odabrani := odabraniAdresati(svi, adrese, dodatne)
	if len(odabrani) == 0 && !kopijaMeni {
		return nil, fmt.Errorf("odaberi barem jednu adresu")
	}
	if _, vec := s.slanjeUTijeku.LoadOrStore(a.ID, true); vec {
		return nil, ErrSlanjeUTijeku
	}
	defer s.slanjeUTijeku.Delete(a.ID)
	ctx, gotovo := context.WithTimeout(context.WithoutCancel(ctx), rokSlanjaAkta)
	defer gotovo()
	poruka.PDF = pdf
	return s.predajPisma(ctx, pp, racun, u, a, odabrani, kopijaMeni, poruka)
}

// aktZaSlanje je akt koji osoba smije poslati: postoji, smije se slati
// (ZabranaSlanja) i osoba ga smije slati (SmijeSlati)
func (s *AktService) aktZaSlanje(ctx context.Context, perms *models.UserPermissions, u *models.User, id string) (*models.Akt, error) {
	a, err := s.repo.GetAkt(ctx, id)
	switch {
	case err != nil:
		return nil, err
	case a == nil:
		return nil, fmt.Errorf("akt ne postoji")
	}
	if err := ZabranaSlanja(a); err != nil {
		return nil, err
	}
	if !s.SmijeSlati(perms, u, a) {
		return nil, fmt.Errorf("%w: akt šalje onaj tko ga smije ovjeriti ili dežurni operater u COP-u sektora %s", ErrUnauthorized, a.Sektor)
	}
	return a, nil
}

// odabraniAdresati su odabrane adrese s popisa "na znanje" i dodatne
// adrese koje na njemu nisu, svaka jednom
func odabraniAdresati(svi []Adresat, adrese, dodatne []string) []Adresat {
	var odabrani []Adresat
	for _, x := range svi {
		if slices.Contains(adrese, x.Adresa) {
			odabrani = append(odabrani, x)
		}
	}
	for _, adr := range dodatne {
		if !slices.ContainsFunc(odabrani, func(x Adresat) bool { return x.Adresa == adr }) {
			odabrani = append(odabrani, Adresat{Naziv: "dodatno upisano", Adresa: adr})
		}
	}
	return odabrani
}

// predajPisma predaje pisma poslužitelju i zapis o svakom pismu sprema čim
// se zna je li predano, pa zapis ostaje i kad slanje stane na pola. Kopija
// pošiljatelju (zadnja poruka) nema zapisa.
func (s *AktService) predajPisma(ctx context.Context, pp posta.Postavke, racun posta.Racun, u *models.User, a *models.Akt, odabrani []Adresat, kopijaMeni bool, poruka PorukaAkta) (*IshodSlanja, error) {
	od := mail.Address{Name: u.FullName, Address: u.Email}
	privitak := []posta.Privitak{{Ime: poruka.ImeDatoteke, Vrsta: "application/pdf", Podaci: poruka.PDF}}
	var poruke []posta.Poruka
	for _, x := range odabrani {
		poruke = append(poruke, posta.Poruka{Od: od, Za: mail.Address{Address: x.Adresa}, Predmet: poruka.Predmet, Tekst: poruka.Tekst, Privitci: privitak})
	}
	if kopijaMeni {
		poruke = append(poruke, posta.Poruka{Od: od, Za: od, Predmet: poruka.Predmet, Tekst: poruka.Tekst, Privitci: privitak})
	}
	ishod := &IshodSlanja{}
	var nezapisano error
	_, err := posta.PosaljiRedom(ctx, pp, racun, poruke, func(i int, greska error) {
		if i >= len(odabrani) {
			ishod.Kopija, ishod.KopijaNepotvrdjena = greska == nil, errors.Is(greska, posta.ErrNeZnaSeJeLiPoslano)
			if greska != nil {
				log.Printf("akt %s: kopija pošiljatelju nije poslana: %v", a.Oznaka(), greska)
			}
			return
		}
		if e := s.zapisiPismo(ctx, u, a, odabrani[i], greska, ishod); e != nil && nezapisano == nil {
			nezapisano = e
		}
	})
	if errors.Is(err, posta.ErrPrijava) {
		return nil, fmt.Errorf("poslužitelj je odbio tvoju lozinku e-pošte; ako je promijenjena, upiši novu u profilu")
	}
	if err != nil {
		return nil, err
	}
	if nezapisano != nil {
		return ishod, fmt.Errorf("poslano, ali zapis slanja nije spremljen: %w", nezapisano)
	}
	return ishod, nil
}

// zapisiPismo upisuje ishod jednog pisma u ishod slanja i sprema zapis o
// njemu; grešku spremanja i zapisuje u dnevnik programa
func (s *AktService) zapisiPismo(ctx context.Context, u *models.User, a *models.Akt, x Adresat, greska error, ishod *IshodSlanja) error {
	z := models.SlanjeAkta{AktID: a.ID, Adresa: x.Adresa, Naziv: x.Naziv, Skupina: x.Skupina, PoslaoID: u.ID.String(), Poslao: u.FullName,
		Posiljatelj: u.Email, Kad: time.Now(), Uspjelo: greska == nil, Cvor: s.cvor}
	switch {
	case errors.Is(greska, posta.ErrNeZnaSeJeLiPoslano):
		z.Greska = models.SlanjeBezPotvrde
		ishod.Nepotvrdjeno = append(ishod.Nepotvrdjeno, x.Adresa)
	case greska != nil:
		z.Greska = greska.Error()
		ishod.Greske = append(ishod.Greske, x.Adresa+": "+z.Greska)
	default:
		ishod.Poslano++
	}
	// pismo je već predano, pa se zapis sprema i kad je slanju istekao rok
	if err := s.repo.SaveSlanja(context.WithoutCancel(ctx), []models.SlanjeAkta{z}); err != nil {
		log.Printf("akt %s: zapis slanja na %s nije spremljen (uspjelo: %v): %v", a.Oznaka(), x.Adresa, greska == nil, err)
		return err
	}
	return nil
}

// ErrSlanjeBezIzvornika: akt se šalje kao izvornik, a PDF izvornika još nije
// stigao na ovo računalo. Akt je u zajedničkom kanalu, pa ga svako računalo
// dohvaća i ne otpušta: stigne kad ga ima računalo s kojim se razmjenjuje.
// Ne upućuje na računalo na kojem je akt ovjeren: nakon zamjene skena
// izvornik ima računalo na kojem je sken zamijenjen.
var ErrSlanjeBezIzvornika = errors.New("akt nije poslan: izvornik akta, PDF kakav je ovjeren, još nije stigao na ovo računalo, a primatelji dobivaju baš njega. " +
	"Stići će kad se ovo računalo razmijeni s računalom koje ga ima. Tada akt pošalji odavde, ili ga dotad pošalji s tog računala")

// privitakAkta je PDF koji primatelji dobivaju: izvornik akta, a PDF koji
// izradi program (nacrtan) samo kad akt izvornika nema. Izvornik koji
// postoji, a nije ovdje ili se ne da pročitati, ne zamjenjuje se crtežom:
// primatelji bi dobili PDF koji nije izvornik.
func (s *AktService) privitakAkta(ctx context.Context, id string, nacrtan []byte, greskaPDF error) ([]byte, error) {
	pdf, err := s.Izvornik(ctx, id)
	switch {
	case errors.Is(err, ErrIzvornikAktaNijeOvdje):
		return nil, ErrSlanjeBezIzvornika
	case err != nil:
		return nil, fmt.Errorf("akt nije poslan: izvornik akta nije se dao pročitati (%w)", err)
	case len(pdf) > 0:
		return pdf, nil
	case greskaPDF != nil:
		return nil, fmt.Errorf("akt nije poslan: %w", greskaPDF)
	case len(nacrtan) == 0:
		return nil, fmt.Errorf("PDF akta nije dostupan")
	}
	return nacrtan, nil
}

// racunKorisnika vraća korisnikov račun e-pošte s otključanom lozinkom
func (s *AktService) racunKorisnika(ctx context.Context, u *models.User) (posta.Racun, error) {
	if u == nil {
		return posta.Racun{}, ErrUnauthorized
	}
	if gledaTudjimOcima(ctx) {
		return posta.Racun{}, fmt.Errorf("%w: tuđa lozinka e-pošte ne koristi se ni tuđim očima", ErrTudjimOcima)
	}
	racun, razlog, err := s.vazeciRacunPoste(ctx, u.ID.String())
	if err != nil {
		return posta.Racun{}, err
	}
	if razlog != "" {
		return posta.Racun{}, fmt.Errorf("%w: %s, pa ju je program obrisao", ErrNemaLozinkePoste, razlog)
	}
	if racun == nil {
		return posta.Racun{}, ErrNemaLozinkePoste
	}
	lozinka, err := posta.Otkljucaj(s.kljucPoste(), racun.Lozinka)
	if err != nil {
		return posta.Racun{}, err
	}
	return posta.Racun{Korisnik: racun.Korisnik, Lozinka: lozinka}, nil
}

// RacunPosteOtkljucan vraća korisnikov račun e-pošte s lozinkom. Služi kad
// korisnik sam traži da se isti račun domene upiše i drugdje, npr. za
// mletva.voda.hr — ne za potiho posuđivanje tuđe lozinke.
func (s *AktService) RacunPosteOtkljucan(ctx context.Context, u *models.User) (korisnik, lozinka string, err error) {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return "", "", err
	}
	return r.Korisnik, r.Lozinka, nil
}

// ErrNemaLozinkePoste: korisnik još nije upisao lozinku e-pošte
var ErrNemaLozinkePoste = errors.New("upiši lozinku e-pošte u profilu (Profil › Lozinka e-pošte)")

// Sanducic vraća stranicu korisnikove pošte iz mape, najnovije prvo
func (s *AktService) Sanducic(ctx context.Context, u *models.User, mapa, trazi string, stranica, poStranici int) ([]posta.Pismo, int, error) {
	pp := s.Posta(ctx)
	if !pp.Podesena() {
		return nil, 0, fmt.Errorf("e-pošta nije uključena: administrator upisuje poslužitelj u Administraciji › E-pošta")
	}
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return nil, 0, err
	}
	if stranica < 1 {
		stranica = 1
	}
	return posta.Sanducic(ctx, pp, r, mapa, trazi, (stranica-1)*poStranici, poStranici)
}

// MapeSanducica vraća mape s brojem nepročitanih
func (s *AktService) MapeSanducica(ctx context.Context, u *models.User) ([]posta.Mapa, error) {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return nil, err
	}
	return posta.SveMape(ctx, s.Posta(ctx), r)
}

// PremjestiPisma seli pisma u mapu (deleteditems, archive ili Id korisnikove mape)
func (s *AktService) PremjestiPisma(ctx context.Context, u *models.User, ids []string, mapa string) error {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return err
	}
	return posta.Premjesti(ctx, s.Posta(ctx), r, ids, mapa)
}

// ObrisiTrajno briše pisma iz Obrisanog (u oporavljive stavke Exchangea)
func (s *AktService) ObrisiTrajno(ctx context.Context, u *models.User, ids []string) error {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return err
	}
	return posta.ObrisiTrajno(ctx, s.Posta(ctx), r, ids)
}

// OznaciProcitanoVise označi više pisama
func (s *AktService) OznaciProcitanoVise(ctx context.Context, u *models.User, stavke []posta.Stavka, procitano bool) error {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return err
	}
	return posta.OznaciProcitanoVise(ctx, s.Posta(ctx), r, stavke, procitano)
}

// OznaciProcitano označi pismo pročitanim ili nepročitanim
func (s *AktService) OznaciProcitano(ctx context.Context, u *models.User, id, changeKey string, procitano bool) error {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return err
	}
	return posta.OznaciProcitano(ctx, s.Posta(ctx), r, id, changeKey, procitano)
}

// ObrisiPismo premješta pismo u Obrisano
func (s *AktService) ObrisiPismo(ctx context.Context, u *models.User, id string) error {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return err
	}
	return posta.Obrisi(ctx, s.Posta(ctx), r, id)
}

// NovoPismo je pismo koje korisnik šalje iz sandučića
type NovoPismo struct {
	Za, Kopija string // adrese odvojene zarezom
	Predmet    string
	Tekst      string
	HTML       string // oblikovano tijelo iz uređivača; Tekst se tada izvodi iz njega
	OdgovorNa  string // Message-ID
	Privitci   []posta.Privitak
	Proslijedi []string // ID-ovi privitaka iz pisma koje se prosljeđuje
	// ProslijediIme su njihova imena, istim redom; prazno je za sliku iz tijela
	ProslijediIme []string
}

// ImeProslijedjenog je ime i-tog privitka iz Proslijedi; prazno kad ga nema
func (n NovoPismo) ImeProslijedjenog(i int) string {
	if i >= len(n.ProslijediIme) {
		return ""
	}
	return n.ProslijediIme[i]
}

// primateljiPisma su adrese iz polja Za i Kopija. Neispravna adresa se javlja,
// a ne preskače bez riječi (plan Sandučića, novo ponašanje 2).
func primateljiPisma(n NovoPismo) (za, kopija []mail.Address, err error) {
	if krive := posta.NeispravneAdrese(n.Za + "," + n.Kopija); len(krive) > 0 {
		return nil, nil, fmt.Errorf("pismo nije poslano, jer ove adrese nisu ispravne: %s; ispravi ih ili makni", strings.Join(krive, ", "))
	}
	for _, a := range posta.Adrese(n.Za) {
		za = append(za, mail.Address{Address: a})
	}
	for _, a := range posta.Adrese(n.Kopija) {
		kopija = append(kopija, mail.Address{Address: a})
	}
	if len(za) == 0 {
		return nil, nil, fmt.Errorf("upiši barem jednu ispravnu adresu primatelja")
	}
	return za, kopija, nil
}

// PosaljiPismo šalje pismo s korisnikova računa
func (s *AktService) PosaljiPismo(ctx context.Context, u *models.User, n NovoPismo) error {
	pp := s.Posta(ctx)
	if !pp.Podesena() {
		return fmt.Errorf("e-pošta nije uključena")
	}
	if u.Email == "" {
		return fmt.Errorf("u tvom profilu nema adrese e-pošte; s nje se šalje")
	}
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return err
	}
	m := posta.Poruka{Od: mail.Address{Name: u.FullName, Address: u.Email}, Predmet: strings.TrimSpace(n.Predmet), Tekst: n.Tekst, OdgovorNa: n.OdgovorNa, Privitci: n.Privitci}
	if h := posta.OcistiHTML(n.HTML); h != "" {
		m.HTML = h
		if strings.TrimSpace(m.Tekst) == "" {
			m.Tekst = posta.TekstIzHTML(h)
		}
		ugradiSlike(&m)
	}
	if m.Primatelji, m.Kopija, err = primateljiPisma(n); err != nil {
		return err
	}
	if m.Predmet == "" {
		return fmt.Errorf("upiši predmet")
	}
	proslijedjeni, err := preuzmiProslijedjene(ctx, pp, r, n)
	if err != nil {
		return err
	}
	m.Privitci = append(m.Privitci, proslijedjeni...)
	greske, err := posta.Posalji(ctx, pp, r, []posta.Poruka{m})
	if err != nil {
		if errors.Is(err, posta.ErrPrijava) {
			return fmt.Errorf("poslužitelj je odbio tvoju lozinku e-pošte; ako je promijenjena, upiši novu u profilu")
		}
		return err
	}
	if greske[0] != nil {
		return greske[0]
	}
	return nil
}

// preuzmiProslijedjene preuzima privitke izvornog pisma koji idu uz novo
func preuzmiProslijedjene(ctx context.Context, pp posta.Postavke, r posta.Racun, n NovoPismo) ([]posta.Privitak, error) {
	var out []posta.Privitak
	for i, id := range n.Proslijedi {
		p, podaci, err := posta.PreuzmiPrivitak(ctx, pp, r, id)
		if err != nil {
			ime := "slika iz izvornog pisma"
			if v := n.ImeProslijedjenog(i); v != "" {
				ime = "privitak „" + v + "”"
			}
			return nil, fmt.Errorf("pismo nije poslano, jer se %s ne može preuzeti: %w", ime, err)
		}
		out = append(out, posta.Privitak{Ime: p.Ime, Vrsta: p.Vrsta, Podaci: podaci})
	}
	return out, nil
}

// Pismo otvara jedno pismo iz korisnikova sandučića
func (s *AktService) Pismo(ctx context.Context, u *models.User, id string) (*posta.Pismo, error) {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return nil, err
	}
	return posta.ProcitajPismo(ctx, s.Posta(ctx), r, id)
}

// Privitak preuzima datoteku privitka iz korisnikova sandučića
func (s *AktService) Privitak(ctx context.Context, u *models.User, id string) (*posta.PrivitakPisma, []byte, error) {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return nil, nil, err
	}
	return posta.PreuzmiPrivitak(ctx, s.Posta(ctx), r, id)
}

// ---- adresar tvrtke ----

// Imenik traži osobe u adresaru tvrtke (Exchange) po dijelu imena ili adrese
func (s *AktService) Imenik(ctx context.Context, u *models.User, upit string) ([]posta.Kontakt, error) {
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return nil, err
	}
	return posta.Imenik(ctx, s.Posta(ctx), r, upit)
}

// RazlikaKontakta je jedno polje kontakta uspoređeno s adresarom
type RazlikaKontakta struct {
	Polje, Naziv, GoCOP, Exchange string
	Stanje                        string // isto, novo (goCOP prazan), drugacije, nema (adresar nema)
}

// Razlikuje javlja treba li odluka: novo ili drugačije
func (r RazlikaKontakta) Razlikuje() bool { return r.Stanje == "novo" || r.Stanje == "drugacije" }

// UsporedbaKontakta je jedan djelatnik prema adresaru tvrtke
type UsporedbaKontakta struct {
	User      models.User
	Kontakt   *posta.Kontakt    // najbolji pogodak; nil kad nije pronađen
	Kandidati int               // koliko je osoba adresar vratio za ime
	Polja     []RazlikaKontakta // e-pošta, mobitel, fiksni, redom
	Razlike   []RazlikaKontakta // samo polja koja traže odluku
}

// UsporediImenik prolazi djelatnike i za svakoga u adresaru tvrtke nađe
// osobu istog imena, pa usporedi adresu i telefone. Čita se preko računa
// prijavljenog korisnika.
// napredak, kad je zadan, javlja koliko je djelatnika obrađeno.
func (s *AktService) UsporediImenik(ctx context.Context, perms *models.UserPermissions, u *models.User, sektor string, napredak func(sto string, gotovo, ukupno int)) ([]UsporedbaKontakta, error) {
	if perms == nil || (!perms.IsGlobalAdmin && len(perms.AdminSectors) == 0) {
		return nil, ErrUnauthorized
	}
	// Imenik se uspoređuje po sektoru. Svi odjednom su stotine prijava na
	// poslužitelj e-pošte u kratkom vremenu; on ih odbije i zaključa račun,
	// pa poslije ne prolazi ni jedan jedini upit.
	if strings.TrimSpace(sektor) == "" {
		return nil, fmt.Errorf("odaberi sektor: imenik se uspoređuje po sektoru, jer svi odjednom preopterete poslužitelj e-pošte")
	}
	r, err := s.racunKorisnika(ctx, u)
	if err != nil {
		return nil, err
	}
	pp := s.Posta(ctx)
	svi, err := s.users.ListUsers(sektor, 0, "", "", string(repository.StanjeUkljucen))
	if err != nil {
		return nil, err
	}
	// adresar se pita za svakoga zasebno; nekoliko upita ide usporedno, jer
	// ih je stotine, a svaki traje koliko i jedan zahtjev poslužitelju
	//
	// Odbijena prijava prekida cijeli posao: lozinka neće postati ispravna
	// usred prolaza, pa bi ostatak bio nekoliko stotina uzaludnih upita
	// poslužitelju e-pošte i minuta čekanja na grešku koja je već poznata.
	ctx, odustani := context.WithCancel(ctx)
	defer odustani()
	// Svaki upit adresaru nosi svoju NTLM prijavu, a djelatnika su stotine.
	// Stotine prijava u pola minute Exchange razumije kao napad i zaključa
	// račun, pa nakon toga ne prolazi ni jedan jedini upit, ni za mali
	// sektor. Zato se ide polako: dva upita usporedno i najviše tri u
	// sekundi. Usporedba svih sektora tako traje nekoliko minuta, što je za
	// posao u pozadini prihvatljivo, a račun ostaje otključan.
	takt := time.NewTicker(time.Second / 3)
	defer takt.Stop()
	p := &prolazImenika{pp: pp, r: r, svi: svi, napredak: napredak, odustani: odustani, takt: takt,
		out: make([]UsporedbaKontakta, len(svi))}
	return p.prodji(ctx)
}

// prolazImenika je stanje jedne usporedbe: radnici upisuju svaki svoj
// redak u out, a pod mu broje obrađene i uspjele te pamte prvu grešku
type prolazImenika struct {
	pp       posta.Postavke
	r        posta.Racun
	svi      []models.User
	napredak func(sto string, gotovo, ukupno int)
	odustani context.CancelFunc
	takt     *time.Ticker
	out      []UsporedbaKontakta

	mu              sync.Mutex
	prva            error
	gotovo, uspjelo int
}

// prodji pušta dva radnika na djelatnike i čeka ih; i jedna greška poništi
// cijeli rezultat
func (p *prolazImenika) prodji(ctx context.Context) ([]UsporedbaKontakta, error) {
	red := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.radi(ctx, red)
		}()
	}
	p.posalji(ctx, red)
	close(red)
	wg.Wait()
	if p.prva != nil {
		return nil, p.prva
	}
	return p.imenovani(), nil
}

// posalji daje radnicima djelatnike s imenom, redom; nakon prekida ostatak se ne pita
func (p *prolazImenika) posalji(ctx context.Context, red chan<- int) {
	for i := range p.svi {
		if strings.TrimSpace(p.svi[i].FullName) == "" {
			continue
		}
		select {
		case red <- i:
		case <-ctx.Done():
			return
		}
	}
}

// radi je jedan radnik: svaki djelatnik čeka svoj takt, pa se u sekundi
// pita najviše tri djelatnika
func (p *prolazImenika) radi(ctx context.Context, red <-chan int) {
	for i := range red {
		select {
		case <-p.takt.C:
		case <-ctx.Done():
			return
		}
		p.obradi(ctx, i)
	}
}

// obradi pita adresar za jednog djelatnika i upiše njegov redak; i
// djelatnik s greškom ulazi u napredak
func (p *prolazImenika) obradi(ctx context.Context, i int) {
	x := p.svi[i]
	kandidati, err := p.kandidati(ctx, x)
	if err != nil {
		p.zabiljeziGresku(err)
		p.out[i] = UsporedbaKontakta{User: x}
		p.javi(x.FullName)
		return
	}
	u := usporedbaDjelatnika(x, kandidati)
	p.mu.Lock()
	p.uspjelo++
	p.mu.Unlock()
	p.out[i] = u
	p.javi(x.FullName)
}

// kandidati pita adresar adresom djelatnika, a imenom kad adrese nema ili
// za nju nema nikoga
func (p *prolazImenika) kandidati(ctx context.Context, x models.User) ([]posta.Kontakt, error) {
	var kandidati []posta.Kontakt
	var err error
	if x.Email != "" {
		kandidati, err = posta.Imenik(ctx, p.pp, p.r, x.Email)
	}
	if err == nil && len(kandidati) == 0 {
		kandidati, err = posta.Imenik(ctx, p.pp, p.r, x.FullName)
	}
	return kandidati, err
}

// zabiljeziGresku pamti prvu grešku; odbijena prijava prekida prolaz
func (p *prolazImenika) zabiljeziGresku(err error) {
	p.mu.Lock()
	if p.prva == nil {
		p.prva = err
	}
	p.mu.Unlock()
	if errors.Is(err, posta.ErrPrijava) {
		// Prvi upit odbijen znači kriva lozinka. Odbijen nakon
		// niza uspjelih ne znači to: poslužitelj je stao
		// primati toliko prijava u kratkom vremenu.
		p.mu.Lock()
		if p.uspjelo > 0 {
			p.prva = fmt.Errorf("poslužitelj e-pošte prestao je primati upite nakon %d djelatnika: previše prijava u kratkom vremenu. Lozinka je vjerojatno ispravna — pokušaj usporedbu po sektoru", p.uspjelo)
		}
		p.mu.Unlock()
		p.odustani()
	}
}

// javi broji obrađenog djelatnika; napredak se zove izvan brave
func (p *prolazImenika) javi(ime string) {
	p.mu.Lock()
	p.gotovo++
	g := p.gotovo
	p.mu.Unlock()
	if p.napredak != nil {
		p.napredak(ime, g, len(p.svi))
	}
}

// imenovani su retci djelatnika s imenom, redom popisa
func (p *prolazImenika) imenovani() []UsporedbaKontakta {
	var puni []UsporedbaKontakta
	for i := range p.out {
		if strings.TrimSpace(p.svi[i].FullName) != "" {
			puni = append(puni, p.out[i])
		}
	}
	return puni
}

// usporedbaDjelatnika uspoređuje djelatnika s najboljim pogotkom adresara
func usporedbaDjelatnika(x models.User, kandidati []posta.Kontakt) UsporedbaKontakta {
	u := UsporedbaKontakta{User: x, Kandidati: len(kandidati)}
	if k := najboljiKontakt(kandidati, x); k != nil {
		u.Kontakt = k
		u.Polja = poljaKontakta(x, *k)
		for _, p := range u.Polja {
			if p.Razlikuje() {
				u.Razlike = append(u.Razlike, p)
			}
		}
	}
	return u
}

// najboljiKontakt bira osobu iz adresara: istu adresu, pa isto ime; kad
// je više osoba istog imena, ne pogađa
func najboljiKontakt(k []posta.Kontakt, u models.User) *posta.Kontakt {
	for i := range k {
		if u.Email != "" && strings.EqualFold(k[i].Email, u.Email) {
			return &k[i]
		}
	}
	var istoIme []int
	for i := range k {
		if kljucImena(k[i].Ime) == kljucImena(u.FullName) {
			istoIme = append(istoIme, i)
		}
	}
	if len(istoIme) == 1 {
		return &k[istoIme[0]]
	}
	if len(istoIme) == 0 && len(k) == 1 {
		return &k[0]
	}
	return nil
}

func poljaKontakta(u models.User, k posta.Kontakt) []RazlikaKontakta {
	stanje := func(gocop, exch string, isto bool) string {
		switch {
		case exch == "":
			return "nema"
		case strings.TrimSpace(gocop) == "":
			return "novo"
		case isto:
			return "isto"
		}
		return "drugacije"
	}
	return []RazlikaKontakta{
		{"email", "E-pošta", u.Email, k.Email, stanje(u.Email, k.Email, strings.EqualFold(strings.TrimSpace(u.Email), k.Email))},
		{"mobile_phone", "Mobitel", u.MobilePhone, k.Mobitel, stanje(u.MobilePhone, k.Mobitel, posta.SamoZnamenke(u.MobilePhone) == posta.SamoZnamenke(k.Mobitel))},
		{"phone", "Fiksni telefon", u.Phone, k.Telefon, stanje(u.Phone, k.Telefon, posta.SamoZnamenke(u.Phone) == posta.SamoZnamenke(k.Telefon))},
	}
}

func zahtjevKontakta(x *models.User, polja map[string]string) UpdateUserRequest {
	req := UpdateUserRequest{ID: x.ID, Username: x.Username, FullName: x.FullName, Title: x.Title, IsGlobalAdmin: x.IsGlobalAdmin, OrgType: x.OrgType, OrgName: x.OrgName,
		Phone: x.Phone, MobilePhone: x.MobilePhone, ShortPhone: x.ShortPhone, ShortMobile: x.ShortMobile, Email: x.Email, IsActive: x.IsActive,
		izAdresara: true}
	for polje, v := range polja {
		v = strings.TrimSpace(v)
		switch polje {
		case "email":
			req.Email = strings.ToLower(v)
		case "mobile_phone":
			req.MobilePhone = posta.FormatirajTelefon(v)
		case "phone":
			req.Phone = posta.FormatirajTelefon(v)
		}
	}
	return req
}

// PrimijeniKontakt upisuje odabrana polja iz adresara u djelatnika. Svoju
// adresu e-pošte (na nju ide PIN za prijavu izvana) osoba ovdje ne mijenja:
// to ide s profila, uz trenutnu lozinku (ErrVlastitaAdresaIzAdresara, a ne
// mijenja se ni ostatak retka). Tuđe adrese mijenja kao administrator.
func (s *AktService) PrimijeniKontakt(ctx context.Context, perms *models.UserPermissions, userID string, polja map[string]string) error {
	id, err := uuid.Parse(userID)
	if err != nil {
		return fmt.Errorf("nepoznat djelatnik")
	}
	x, err := s.users.GetUserByID(id)
	if err != nil || x == nil {
		return fmt.Errorf("nepoznat djelatnik")
	}
	if v, ok := polja["email"]; ok && (perms == nil || perms.User.ID == x.ID) && !istaAdresa(v, x.Email) {
		return ErrVlastitaAdresaIzAdresara
	}
	if _, err := s.users.UpdateUser(perms, zahtjevKontakta(x, polja)); err != nil {
		if ime := strings.TrimSpace(x.FullName); ime != "" {
			return fmt.Errorf("%s: %w", ime, err)
		}
		return err
	}
	return nil
}

// PredlozenaAdresa je adresa koju obrazac pisma nudi dok korisnik tipka
type PredlozenaAdresa struct {
	Ime   string `json:"ime"`
	Email string `json:"email"`
	Izvor string `json:"izvor"` // djelatnik, primatelj, služba, adresar
}

// AdreseZaPismo traži adrese po dijelu imena ili adrese: među djelatnicima,
// u registru primatelja i službi, pa u adresaru tvrtke (Exchange) kad je
// korisnik povezan. Najviše 15 pogodaka, bez ponavljanja adrese.
func (s *AktService) AdreseZaPismo(ctx context.Context, u *models.User, upit string) []PredlozenaAdresa {
	upit = strings.ToLower(strings.TrimSpace(upit))
	if len([]rune(upit)) < 2 {
		return nil
	}
	var out []PredlozenaAdresa
	vidjeno := map[string]bool{}
	dodaj := func(ime, email, izvor string) {
		email = strings.ToLower(strings.TrimSpace(email))
		if email == "" || vidjeno[email] || len(out) >= 15 {
			return
		}
		if !strings.Contains(strings.ToLower(ime), upit) && !strings.Contains(email, upit) {
			return
		}
		vidjeno[email] = true
		out = append(out, PredlozenaAdresa{Ime: strings.TrimSpace(ime), Email: email, Izvor: izvor})
	}
	if svi, err := s.users.ListUsers("", 0, "", "", string(repository.StanjeUkljucen)); err == nil {
		for _, x := range svi {
			dodaj(x.FullName, x.Email, "djelatnik")
		}
	}
	if pr, err := s.repo.ListPrimatelji(ctx, ""); err == nil {
		for _, p := range pr {
			for _, a := range posta.Adrese(p.Email) {
				dodaj(p.Naziv, a, "primatelj")
			}
		}
	}
	if s.territories != nil {
		if sl, err := s.territories.ListSluzbe(ctx, 0); err == nil {
			for _, x := range sl {
				for _, a := range posta.Adrese(x.Email) {
					dodaj(x.Naziv, a, "služba")
				}
			}
		}
	}
	if len(out) < 15 && u != nil {
		if k, err := s.Imenik(ctx, u, upit); err == nil {
			for _, x := range k {
				dodaj(x.Ime, x.Email, "adresar")
			}
		}
	}
	return out
}

// ---- potpis e-pošte ----

// Potpis vraća korisnikov potpis e-pošte (HTML); prazno kad ga nije spremio.
// Čisti se i pri čitanju, jer je potpis spremljen u ranijem izdanju prošao
// slabiji čistač.
func (s *AktService) Potpis(ctx context.Context, userID string) string {
	h, _ := s.repo.GetPotpis(ctx, userID) // potpis koji se ne da pročitati vrijedi kao nespremljen
	return posta.OcistiHTML(h)
}

// SpremiPotpis sprema korisnikov potpis; prazan potpis ga briše
func (s *AktService) SpremiPotpis(ctx context.Context, u *models.User, html string) error {
	if u == nil {
		return ErrUnauthorized
	}
	return s.repo.SavePotpis(ctx, &repository.PotpisPoste{UserID: u.ID.String(), HTML: posta.OcistiHTML(html)})
}

// LogoZaPotpis je adresa s koje se logo organizacije prikazuje u potpisu;
// pri slanju se zamijeni ugrađenom slikom
const LogoZaPotpis = "/posta/logo.png"

// ZadaniPotpis slaže potpis po uzoru na potpis iz Outlooka: logo lijevo,
// desno organizacija, VGO i centar, funkcija, ime s titulom, telefoni i
// adresa
func (s *AktService) ZadaniPotpis(u *models.User) string {
	esc := html.EscapeString
	t := models.Terms()
	org := t.OrgName
	if org == "" {
		org = "Hrvatske vode"
	}
	var jedinice []string
	telCOP := ""
	d := najvisaDuznost(u)
	if d != nil && d.SectorID != nil {
		if sektori, err := s.users.ListSectors(); err == nil {
			for _, sek := range sektori {
				if sek.ID == *d.SectorID {
					if sek.VgoName != "" {
						jedinice = append(jedinice, strings.ToUpper(sek.VgoName))
					}
					telCOP = sek.Phone
				}
			}
		}
	}
	if len(jedinice) == 0 && u.OrgName != "" && !strings.EqualFold(u.OrgName, org) {
		jedinice = append(jedinice, strings.ToUpper(u.OrgName))
	}
	if t.Center != "" {
		jedinice = append(jedinice, strings.ToUpper(t.Center))
	}
	plava := "color:#003366"
	var b strings.Builder
	b.WriteString(`<p>Srdačan pozdrav,</p><table cellspacing="0" cellpadding="0" style="border-collapse:collapse"><tr>`)
	if t.HasLogo() {
		b.WriteString(`<td style="padding:6px 14px 0 0;vertical-align:top"><img src="` + LogoZaPotpis + `" alt="` + esc(org) + `" width="64" style="width:64px;height:auto"></td>`)
	}
	b.WriteString(`<td style="padding:6px 0 0 0;vertical-align:top;font-family:Arial,sans-serif;font-size:10.5pt">`)
	b.WriteString(`<div style="` + plava + `"><b>` + strings.ToUpper(esc(org)) + `</b></div>`)
	if len(jedinice) > 0 {
		b.WriteString(`<div style="` + plava + `;font-size:10pt">` + esc(strings.Join(jedinice, "<br>")) + `</div>`)
	}
	if d != nil && d.Title != "" {
		b.WriteString(`<div><b>` + esc(d.Title) + `</b></div>`)
	}
	b.WriteString(`<div><b>` + esc(u.FullName) + `</b>`)
	if u.Title != "" {
		b.WriteString(`, ` + esc(u.Title))
	}
	b.WriteString(`</div>`)
	if u.Phone != "" {
		b.WriteString(`<div>Tel: <span style="` + plava + `">` + esc(u.Phone) + `</span></div>`)
	}
	if telCOP != "" && posta.SamoZnamenke(telCOP) != posta.SamoZnamenke(u.Phone) {
		b.WriteString(`<div>Tel (` + esc(t.Center) + `): <span style="` + plava + `">` + esc(telCOP) + `</span></div>`)
	}
	if u.MobilePhone != "" {
		b.WriteString(`<div>Gsm: <span style="` + plava + `">` + esc(u.MobilePhone) + `</span></div>`)
	}
	if u.Email != "" {
		b.WriteString(`<div><a href="mailto:` + esc(u.Email) + `" style="` + plava + `">` + esc(u.Email) + `</a></div>`)
	}
	b.WriteString(`</td></tr></table>`)
	return strings.ReplaceAll(b.String(), esc("<br>"), "<br>")
}

// ugradiSlike zamjenjuje u HTML-u pisma logo organizacije i slike zapisane
// kao data: URI ugrađenim slikama (cid:), jer ih klijenti tako prikazuju
func ugradiSlike(m *posta.Poruka) {
	if m.HTML == "" {
		return
	}
	t := models.Terms()
	if t.HasLogo() && strings.Contains(m.HTML, LogoZaPotpis) {
		m.HTML = strings.ReplaceAll(m.HTML, `"`+LogoZaPotpis+`"`, `"cid:logo@gocop"`)
		m.Ugradjene = append(m.Ugradjene, posta.Privitak{Ime: "logo" + nastavakSlike(t.LogoMime), Vrsta: t.LogoMime, Podaci: t.Logo, ContentID: "logo@gocop"})
	}
	n := 0
	m.HTML = reDataSlika.ReplaceAllStringFunc(m.HTML, func(x string) string {
		g := reDataSlika.FindStringSubmatch(x)
		podaci, err := base64.StdEncoding.DecodeString(g[2])
		if err != nil {
			return x
		}
		n++
		id := fmt.Sprintf("slika%d@gocop", n)
		m.Ugradjene = append(m.Ugradjene, posta.Privitak{Ime: fmt.Sprintf("slika%d%s", n, nastavakSlike("image/"+g[1])), Vrsta: "image/" + g[1], Podaci: podaci, ContentID: id})
		return `src="cid:` + id + `"`
	})
}

var reDataSlika = regexp.MustCompile(`src="data:image/(png|jpeg|gif|webp);base64,([A-Za-z0-9+/=\s]+)"`)

func nastavakSlike(mime string) string {
	switch strings.ToLower(mime) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/svg+xml":
		return ".svg"
	case "image/webp":
		return ".webp"
	}
	return ""
}

// poredakUloga je red od najviše prema nižoj unutar iste razine: voditelj
// prije zamjenika, sektor prije područja, područje prije dionice
var poredakUloga = []models.Role{
	models.RoleGlobalAdmin, models.RoleNationalLeader, models.RoleNationalDeputy, models.RoleMainCenterLeader, models.RoleMainCenterDeputy,
	models.RoleSectorMainDeputy, models.RoleSectorLeader, models.RoleSectorDeputy, models.RoleSectorAreaDeputy, models.RoleCopLeader, models.RoleCopDeputy,
	models.RoleAreaAdmin, models.RoleAreaLeader, models.RoleAreaDeputy, models.RoleSectionLeader, models.RoleSectionDeputy,
}

func mjestoUloge(r models.Role) int {
	for i, x := range poredakUloga {
		if x == r {
			return i
		}
	}
	return len(poredakUloga) + 1
}

// najvisaDuznost bira najvišu aktivnu dužnost osobe: po razini uloge, pa po
// redu unutar razine; potpis nosi najvišu funkciju, ne nužno primarnu
func najvisaDuznost(u *models.User) *models.Duty {
	var naj *models.Duty
	for i := range u.Duties {
		d := &u.Duties[i]
		if !d.IsActive {
			continue
		}
		if naj == nil || d.Role.Rank() < naj.Role.Rank() || (d.Role.Rank() == naj.Role.Rank() && mjestoUloge(d.Role) < mjestoUloge(naj.Role)) {
			naj = d
		}
	}
	if naj == nil {
		return u.PrimaryDuty()
	}
	return naj
}
