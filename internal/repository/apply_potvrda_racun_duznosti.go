package repository

// Račun uz promjenu dužnosti uprave. Treba li promjena lozinke, uključenosti
// ili brisanje računa potvrdu, ovisi i o tome ima li osoba dužnost uprave
// organizacije. Gleda se uprava koju je potvrdilo računalo s ključem mreže, iz
// knjige (upravaIzKnjige), a ne dužnosti na površini: svako računalo tako
// odluči isto, i dok dio zapisa još stiže, a dužnost koja čeka potvrdu na račun
// ne djeluje. Čim se potvrđena dužnost promijeni, račun se u istoj transakciji
// ponovno izračuna.
//
// Zbog nove uprave ne smije se vratiti ono što je na računu bilo prije nje. Kad
// je dodijeli ili potvrdi računalo s ključem mreže, ono zato potpiše i račun
// kakav je u tom trenutku (potpisiUzUpravu).
//
// Račun bez uprave potvrdu ne treba. Kad uprava ode, promjena koja je na njemu
// čekala prošla bi zato bez ičije odluke. Onu koja daje pristup računalo s
// ključem tada odbije potpisom (odbijBezUprave), a ona koja pristup samo oduzima
// provede se. Izmjenu koju je samo napisalo, npr. ime, a potpis još nema, tada
// potpiše: bez toga bi s njom na račun došla i prava od prije onoga što je u
// međuvremenu potvrđeno, npr. stara lozinka (potpisiVlastitu).
//
// Isključenje računa vrijedi i kad verzija koja ga nosi ne prođe. Verzija nosi sva
// prava odjednom, pa se s novom lozinkom odbije i isključenje, a poništila bi ga i
// kasnija izmjena s računala koje za njega nije znalo. Računalo s ključem ga zato
// upiše svojom verzijom (ostaviIskljucen).
//
// Isto vrijedi i za upravu koja prestane sama, kad joj prođe rok
// (apply_potvrda_istek.go).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sync"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// racuniDuznosti su računi kojima je dužnost id u nekoj svojoj verziji
// pripadala, i je li ijedna od tih verzija davala upravu organizacije
func racuniDuznosti(ctx context.Context, tx *sql.Tx, id string) (racuni []string, uprava bool, err error) {
	verzije, err := verzijeZapisaTx(ctx, tx, EntityDuties, id)
	for _, v := range verzije {
		prava, _ := pravaVerzijeDuznosti(v)
		d := duznostIzPrava(prava)
		if d == nil {
			continue // spomenik ili sadržaj koji se ne da pročitati
		}
		uprava = uprava || d.Role.RazinaUprave() == 1
		if racun := d.UserID.String(); !slices.Contains(racuni, racun) {
			racuni = append(racuni, racun)
		}
	}
	return racuni, uprava, err
}

// racuniDuznostiUprave su racuniDuznosti dužnosti koja je u nekoj verziji davala
// upravu organizacije; inače ih nema
func racuniDuznostiUprave(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	racuni, uprava, err := racuniDuznosti(ctx, tx, id)
	if !uprava {
		return nil, err
	}
	return racuni, err
}

// obnoviRacuneDuznosti ponovno računa račune kojima je neka od dužnosti davala ili
// daje upravu organizacije
func obnoviRacuneDuznosti(ctx context.Context, tx *sql.Tx, duznosti ...string) error {
	var greske error
	for _, id := range duznosti {
		racuni, err := racuniDuznostiUprave(ctx, tx, id)
		for _, racun := range racuni {
			err = errors.Join(err, obnoviRacunDuznosti(ctx, tx, racun, id))
		}
		greske = errors.Join(greske, err)
	}
	return greske
}

// obnoviRacunDuznosti ponovno računa račun, a kad se on time vrati na površinu, i
// dužnost: prije svog računa nije mogla na nju. Račun koji ne prođe (npr. isto
// korisničko ime ima drugi račun) ide među nedovršene, a dužnost se svejedno
// mijenja: oduzimanje uprave ne smije zapeti zbog računa.
func obnoviRacunDuznosti(ctx context.Context, tx *sql.Tx, racun, duznost string) error {
	prije, err := naPovrsini(ctx, tx, EntityUsers, racun)
	if err == nil {
		err = obnoviUSavepointu(ctx, tx, EntityUsers, racun)
	}
	poslije := false
	if err == nil && !prije {
		poslije, err = naPovrsini(ctx, tx, EntityUsers, racun)
	}
	if err == nil && poslije {
		err = obnoviUSavepointu(ctx, tx, EntityDuties, duznost)
	}
	return err
}

// obnoviRacunePaketa ponovno računa račune dužnosti uprave iz primljenog paketa,
// kad je sve iz njega već primijenjeno. Dužnost ne mora biti na površini, a
// mijenja je i odluka o njoj, pa se gleda paket, a ne ono što je prošlo.
func obnoviRacunePaketa(ctx context.Context, tx *sql.Tx, paket []ledger.Version) error {
	var duznosti []string
	for _, v := range paket {
		if p, ok := potvrdaZapisa(v); ok && p.Entitet == EntityDuties {
			duznosti = append(duznosti, p.Zapis)
		}
		if v.Entity == EntityDuties {
			duznosti = append(duznosti, v.EntityID)
		}
	}
	slices.Sort(duznosti)
	return obnoviRacuneDuznosti(ctx, tx, slices.Compact(duznosti)...)
}

// racunPrije je račun na računalu s ključem mreže prije izmjene ili odluke koja
// mu može dati ili oduzeti upravu
type racunPrije struct {
	id, prava string
	uprava    bool          // račun je globalni administrator, zastavicom ili dužnošću, ili je to donedavno bio (istekla)
	istekla   bool          // uprava dužnošću je istekla, a račun s time još nije usklađen (uzIsteklu)
	ceka      []string      // oznake promjena prava koje za njega već čekaju potvrdu
	odbijene  []string      // oznake verzija odbijenih samo zato što je odbijena druga s istim pravima
	vlastita  vlastitaPrava // kad ima upravu: vlastitaBezUprave
}

// racuniPrije su računi kojih se izmjena ili odluka tiče. Grešku čitanja (err)
// vraća usklađivanje poslije izmjene, pa se ona ne spremi.
type racuniPrije struct {
	racuni []racunPrije
	err    error
}

// procitajPrije čita račune prije izmjene, na računalu s ključem mreže; drugdje
// ih nema. Račun kojem primljene izmjene nisu uspoređene s odlukama najprije usporedi
// (pregledajPrijeIzmjene).
func procitajPrije(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, racuni ...string) racuniPrije {
	var out racuniPrije
	if !drziKljuc(potpis) {
		return out
	}
	for _, id := range racuni {
		err := pregledajPrijeIzmjene(ctx, tx, rec, potpis, id)
		var p racunPrije
		if err == nil {
			p, err = procitajRacunPrije(ctx, tx, id)
		}
		out.err = errors.Join(out.err, err)
		if p.id != "" {
			out.racuni = append(out.racuni, p)
		}
	}
	return out
}

// procitajRacunPrije čita jedan račun; prazno kad o njemu ne odlučuju potpisane
// odluke
func procitajRacunPrije(ctx context.Context, tx *sql.Tx, id string) (racunPrije, error) {
	s, mjerodavno, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityUsers], EntityUsers, id)
	if err != nil || !mjerodavno {
		return racunPrije{}, err
	}
	p := racunPrije{id: id, prava: s.prava, ceka: s.kojeCekaju(), odbijene: s.prenesenoOdbijene()}
	p.uprava, err = globalni(ctx, tx, id, s)
	if err == nil && !p.uprava {
		p, err = p.uzIsteklu(ctx, tx, s)
	}
	if err == nil && p.uprava {
		p.vlastita, err = vlastitaBezUprave(ctx, tx, id, p.istekla)
	}
	return p, err
}

// globalni: račun u stanju s sada je globalni administrator, zastavicom ili dužnošću
func globalni(ctx context.Context, tx *sql.Tx, id string, s stanjePrava) (bool, error) {
	if citajPrava[pravaRacuna](s.prava).Zastavica {
		return true, nil
	}
	return upravaIzKnjige(ctx, tx, id)
}

// racuniPrijeOdluke je procitajPrije uz odluku o verziji v: sam račun, ili računi
// kojima dužnost pripada, je pripadala ili im je odluka daje
func racuniPrijeOdluke(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, v ledger.Version) racuniPrije {
	if v.Entity == EntityUsers {
		return procitajPrije(ctx, tx, rec, potpis, v.EntityID)
	}
	racuni, _, err := racuniDuznosti(ctx, tx, v.EntityID)
	prije := procitajPrije(ctx, tx, rec, potpis, racuni...)
	prije.err = errors.Join(err, prije.err)
	return prije
}

// procitajPrijeDuznosti je procitajPrije za račun dužnosti id s površine
func procitajPrijeDuznosti(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string) racuniPrije {
	d, err := getDutyTx(ctx, tx, id)
	if err != nil {
		return racuniPrije{err: bezRetka(err)}
	}
	return procitajPrije(ctx, tx, rec, potpis, d.UserID.String())
}

// uskladiRacune poslije izmjene ili odluke o zapisu id na ovom računalu odbija
// promjene koje bi prošle samo zato što je račun izgubio upravu, ponovno računa
// račune dužnosti id i potpisuje one koji su upravu dobili; prije su računi
// prije izmjene
func uskladiRacune(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string, prije racuniPrije) error {
	err := odbijBezUprave(ctx, tx, rec, potpis, prije)
	if err == nil {
		err = obnoviRacuneDuznosti(ctx, tx, id)
	}
	for _, p := range prije.racuni {
		if err == nil {
			err = potpisiUzUpravu(ctx, tx, rec, potpis, p)
		}
	}
	return err
}

// odbijBezUprave: na računu koji je upravo izgubio upravu potpisom odbija
// promjene koje daju pristup (uključenje, lozinka), a dotad su čekale. Tako
// lozinku koju nitko nije potvrdio ne potpiše ni ponovna dodjela uprave, a
// odbijene se vide među odlukama. Prije toga potpisuje vlastitu izmjenu, da se
// ono iza nje usporedi s pravima koja nakon nje vrijede.
func odbijBezUprave(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, prije racuniPrije) error {
	err := prije.err
	for _, p := range prije.racuni {
		if err == nil {
			err = p.uskladiBezUprave(ctx, tx, rec, potpis)
		}
	}
	return err
}

// uskladiBezUprave je odbijBezUprave za jedan račun
func (p racunPrije) uskladiBezUprave(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	izgubio, err := p.izgubioUpravu(ctx, tx)
	if err != nil || !izgubio {
		return err
	}
	// Svaki potpis počinje novo razdoblje, u kojem ranije odbijanje istih prava više ne
	// vrijedi (preneseno), pa se poslije svakoga gleda što bi sad prošlo.
	for _, korak := range []func(context.Context, *sql.Tx, *ledger.Recorder, PotpisMreze) error{
		p.potpisiVlastitu, p.odbijProsle, p.potpisiPreostalu, p.odbijProsle, p.ostaviIskljucen} {
		if err == nil {
			err = korak(ctx, tx, rec, potpis)
		}
	}
	return err
}

// potpisiPreostalu potpisuje vlastitu izmjenu koja je na potpis čekala zbog
// promjene ispred sebe, a te više nema. Bez toga bi na drugim računalima i dalje
// čekala i račun se ondje ne bi dao mijenjati, a ovdje se to ne bi vidjelo.
func (p racunPrije) potpisiPreostalu(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	z, err := vlastitaBezPotpisa(ctx, tx, EntityUsers, p.id)
	if err != nil || z.v == nil {
		return err
	}
	return z.potpisiBezSata(ctx, tx, rec, potpis)
}

// izgubioUpravu: račun je prije izmjene imao upravu, a sad je nema
func (p racunPrije) izgubioUpravu(ctx context.Context, tx *sql.Tx) (bool, error) {
	if !p.uprava {
		return false, nil
	}
	s, _, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityUsers], EntityUsers, p.id)
	if err != nil {
		return false, err
	}
	ima, err := globalni(ctx, tx, p.id, s)
	return !ima, err
}

// potpisiVlastitu potpisuje zadnju vlastitu verziju računa koji je izgubio
// upravu, kad bi bez potpisa prošla s drukčijim pravima nego što treba
// (vlastitaBezUprave). Ime i drugi obični podaci iz nje ostaju. Promjena koja
// ispred nje čeka i bez uprave (npr. da račun postane globalni administrator)
// ostaje na popisu kao zakašnjela.
func (p racunPrije) potpisiVlastitu(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	z := p.vlastita
	if z.v == nil {
		return nil
	}
	s, err := stanjeDrugdje(ctx, tx, ogradePrava[EntityUsers], EntityUsers, p.id)
	if i, _ := s.ishod(z.v.VersionID); err != nil || i.stanje != "" || i.prava == z.prava || z.v.VersionID < s.tocka {
		return err // greška, već odlučeno, ista prava ili je poslije nje potvrđeno drugo
	}
	return z.potpisiBezSata(ctx, tx, rec, potpis)
}

// odbijProsle odbija promjene koje bi sad prošle, a ne smiju (neSmijeProci). Poslije
// svake se stanje računa iznova: iduća promjena može se osloniti na odbijenu.
func (p racunPrije) odbijProsle(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	for {
		s, _, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityUsers], EntityUsers, p.id)
		i := slices.IndexFunc(s.verzije, p.neSmijeProci)
		if err != nil || i < 0 {
			return err
		}
		if err := potpisiOdbijanje(ctx, tx, rec, potpis, s.verzije[i].v); err != nil {
			return err
		}
	}
}

// neSmijeProci: verzija je prije čekala, a bez odluke bi sad dala pristup, ili je bila
// odbijena, a sad bi promijenila prava
func (p racunPrije) neSmijeProci(i ishodVerzije) bool {
	if i.stanje != "" || i.prava == i.prije {
		return false
	}
	return slices.Contains(p.odbijene, i.v.VersionID) ||
		slices.Contains(p.ceka, i.v.VersionID) && dajePristup(i.prije, i.prava)
}

// dajePristup: račun s pravima poslije može nešto što s pravima prije nije
// mogao, ili se u njega ulazi drugom lozinkom. Obrisan račun nema ništa.
func dajePristup(prije, poslije string) bool {
	a, b := citajPrava[pravaRacuna](prije), citajPrava[pravaRacuna](poslije)
	return b.Zastavica && !a.Zastavica || b.Aktivan && !a.Aktivan || b.Lozinka != "" && b.Lozinka != a.Lozinka
}

// ostaviIskljucen: kad je nešto od onoga što je čekalo isključivalo račun, on ostaje
// isključen, s potpisom računala s ključem. Ako je još uključen, ono upiše svoju
// verziju. Upiše je i kad je račun već isključen, a neka verzija koja nije prošla ga
// uključuje (neprovedenoUkljucenje): iduća izmjena nastavlja se na zadnju verziju, pa
// se jedino po vlastitoj vidi je li tko ju je napisao za isključenje znao (znaZaOdluku).
// Inače potpiše isključenje koje je prošlo samo.
func (p racunPrije) ostaviIskljucen(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze) error {
	s, _, err := stanjeIzKnjige(ctx, tx, ogradePrava[EntityUsers], EntityUsers, p.id)
	if err != nil || !zivaPrava(s.prava) {
		return err
	}
	aktivan, treba := ukljucen(s.prava), s.trebaIskljuciti(p.ceka)
	switch {
	case aktivan && treba, !aktivan && s.neprovedenoUkljucenje():
		return ostaviPrava(ctx, tx, rec, potpis, p.id, s, iskljucena(s.prava))
	case treba:
		return potpisiOstavljeno(ctx, tx, rec, potpis, p.id, s, s.prava)
	}
	return nil
}

// neprovedenoUkljucenje: od zadnje potvrde, s njom, neka verzija uključuje račun, a on
// poslije nje nije uključen, jer je odbijena, čeka ili je potpisana s drugim pravima
func (s stanjePrava) neprovedenoUkljucenje() bool {
	poslije := s.prava
	for _, i := range slices.Backward(s.verzije) {
		if i.v.VersionID >= s.tocka && ukljucen(i.prava) && !ukljucen(poslije) {
			return true
		}
		poslije = i.prije
	}
	return false
}

// ukljucen: račun s pravima prava je uključen
func ukljucen(prava string) bool { return citajPrava[pravaRacuna](prava).Aktivan }

// iskljucena su prava prava isključenog računa
func iskljucena(prava string) string {
	p := citajPrava[pravaRacuna](prava)
	p.Aktivan = false
	return uJSON(p)
}

// ostaviPrava upisuje i potpisuje verziju računa id s pravima prava, a sve ostalo je
// iz stanja s
func ostaviPrava(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string, s stanjePrava, prava string) error {
	if err := upisiSPravima(ctx, tx, rec, s, prava); err != nil {
		return err
	}
	return potpisiOstavljeno(ctx, tx, rec, potpis, id, s, prava)
}

// potpisiOstavljeno potpisuje da na računu id vrijede prava prava (potpisiZadnju). Što
// na računu po stanju s čeka (bez uprave to je zastavica globalnog administratora)
// prije toga odbije: potpis bi to maknuo s popisa, a ovako se vidi među odlukama.
func potpisiOstavljeno(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id string, s stanjePrava, prava string) error {
	var err error
	for _, v := range s.kojeCekaju() {
		i, _ := s.ishod(v)
		err = errors.Join(err, potpisiOdbijanje(ctx, tx, rec, potpis, i.v))
	}
	if err == nil {
		err = potpisiZadnju(ctx, tx, rec, potpis, id, prava)
	}
	return err
}

// upisiSPravima upisuje verziju računa s pravima prava. Kad je račun zadnji mijenjao
// noviji program, ovaj ga ne smije mijenjati, pa verzije nema, a ostalo ide dalje.
func upisiSPravima(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, s stanjePrava, prava string) error {
	v, err := racunSPravima(*s.zadnja, prava) // račun koji postoji ima verziju
	var uv userVersion
	if err == nil {
		err = json.Unmarshal(v.Payload, &uv)
	}
	if err != nil {
		return err
	}
	uv.UpdatedAt, uv.Izmjena = sadaIliPoslije(vrijemeIzmjene(*s.zadnja)), nil
	oznaka, err := rec.Record(ctx, tx, EntityUsers, v.EntityID, uv)
	if errors.Is(err, ledger.ErrNovijaShema) {
		return nil
	}
	if err == nil {
		err = zapamtiVlastitu(ctx, tx, oznaka, true)
	}
	return err
}

// potpisiZadnju potpisuje da nakon zadnje verzije računa koja sama nije odbijena
// vrijede prava prava. Verzija koja se broji kao odbijena samo zato što je ranije
// odbijena neka s istim pravima (preneseno) dolazi u obzir: takva može biti i ona iz
// upisiSPravima. To je verzija iz upisiSPravima, osim kad iza nje stoji neka s
// vremenom koje još nije došlo ili kad nje nema: tada je to ta verzija, da
// isključenje vrijedi i nakon nje. Sat se ne provjerava, kao ni za potpisiOdbijanje.
func potpisiZadnju(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, id, prava string) error {
	s, err := stanjeDrugdje(ctx, tx, ogradePrava[EntityUsers], EntityUsers, id)
	for j := len(s.verzije) - 1; err == nil && j >= 0; j-- {
		if i := &s.verzije[j]; i.stanje != PravaOdbijeno || i.preneseno {
			return vlastitaPrava{v: &i.v, prava: prava}.potpisiBezSata(ctx, tx, rec, potpis)
		}
	}
	return err
}

// trebaIskljuciti: neka od promjena ceka, koje su čekale, isključuje račun, a
// računalo koje ju je napisalo poslije ga nije opet uključilo
func (s stanjePrava) trebaIskljuciti(ceka []string) bool {
	iskljucuju := map[string]bool{}
	for _, i := range s.verzije {
		aktivan := citajPrava[pravaRacuna](i.prava).Aktivan
		switch {
		case aktivan:
			delete(iskljucuju, i.v.NodeID)
		case i.stanje != PravaZamijenjeno && slices.Contains(ceka, i.v.VersionID):
			iskljucuju[i.v.NodeID] = true
		}
	}
	return len(iskljucuju) > 0
}

// potpisiOdbijanje potpisuje odbijanje verzije računa v. Sat se ne provjerava
// kao za potvrdu: odbijena verzija ne vrijedi na kojem god mjestu stajala, a
// opoziv uprave ne smije zapeti zato što je sat drugog računala išao naprijed.
func potpisiOdbijanje(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, v ledger.Version) error {
	prava, _ := pravaVerzijeRacuna(v) // verzija koja je čekala da se pročitati
	return zapisiPotpis(ctx, tx, rec, potpis, v, razmjena.PotvrdaPrava{Prava: prava, Odluka: razmjena.OdlukaOdbijeno,
		Nacin: razmjena.NacinIzmjena, Kad: satOdluke()})
}

// potpisiUzUpravu: račun koji je upravo dobio upravu ostaje kakav je bio prije
// nje (prije), i obrisan, s potpisom kad bi se inače promijenio ili bi njegova
// ranija izmjena čekala. Dok za račun već čeka promjena, uprava se ne
// dodjeljuje: potpis bi tu promjenu maknuo s popisa bez odluke.
func potpisiUzUpravu(ctx context.Context, tx *sql.Tx, rec *ledger.Recorder, potpis PotpisMreze, prije racunPrije) error {
	dobio, err := prije.dobioUpravu(ctx, tx)
	if err != nil || !dobio {
		return err
	}
	if len(prije.ceka) > 0 {
		return ErrRacunCekaPotvrdu
	}
	v, err := zaPotpisUzUpravu(ctx, tx, prije)
	if err != nil || v == nil {
		return err
	}
	if err := potpisiSPravima(ctx, tx, rec, potpis, *v, prije.prava, razmjena.OdlukaPotvrdeno, razmjena.NacinIzmjena, ""); err != nil {
		return err
	}
	return obnoviUSavepointu(ctx, tx, EntityUsers, prije.id)
}

// dobioUpravu: račun prije izmjene nije imao upravu, a sad je ima
func (p racunPrije) dobioUpravu(ctx context.Context, tx *sql.Tx) (bool, error) {
	if p.uprava {
		return false, nil
	}
	return upravaIzKnjige(ctx, tx, p.id)
}

// zaPotpisUzUpravu je verzija računa koju treba potpisati da ostane kakav je
// bio prije; nil kad ostaje i bez potpisa
func zaPotpisUzUpravu(ctx context.Context, tx *sql.Tx, prije racunPrije) (*ledger.Version, error) {
	s, err := stanjeDrugdje(ctx, tx, ogradePrava[EntityUsers], EntityUsers, prije.id)
	if err != nil || s.prava == prije.prava && len(s.kojeCekaju()) == 0 {
		return nil, err
	}
	v := s.zadnjaSPravima(prije.prava)
	if v == nil {
		return nil, errNemaPrava // bez potpisa bi se račun promijenio
	}
	return v, nil
}

// zadnjaSPravima je zadnja verzija s pravima prava o kojoj nije odlučeno; nil
// kad takve nema
func (s stanjePrava) zadnjaSPravima(prava string) *ledger.Version {
	for j := len(s.verzije) - 1; j >= 0; j-- {
		if i := &s.verzije[j]; i.prava == prava && i.odluka == nil {
			return &i.v
		}
	}
	return nil
}

// kojeCekaju su oznake verzija koje po ovom stanju čekaju potvrdu
func (s stanjePrava) kojeCekaju() []string {
	var out []string
	for _, i := range s.verzije {
		if i.stanje == PravaCeka {
			out = append(out, i.v.VersionID)
		}
	}
	return out
}

// prenesenoOdbijene su oznake verzija koje su odbijene samo zato što je odbijena
// druga s istim pravima
func (s stanjePrava) prenesenoOdbijene() []string {
	var out []string
	for _, i := range s.verzije {
		if i.preneseno {
			out = append(out, i.v.VersionID)
		}
	}
	return out
}

// upravaRacuna je upravaIzKnjige koja knjigu čita najviše jednom, tek kad
// zatreba: jedan izračun stanja pita za svaku verziju računa
func upravaRacuna(ctx context.Context, tx *sql.Tx, racun string) func() (bool, error) {
	return sync.OnceValues(func() (bool, error) { return upravaIzKnjige(ctx, tx, racun) })
}

// upravaIzKnjige javlja daje li računu upravu organizacije neka dužnost koju je
// potvrdilo računalo s ključem mreže. Dužnost ne mora biti na površini: ondje je
// nema dok nema računa, područja ili sektora. Dužnost o kojoj ne odlučuju
// potpisane odluke (izvan mreže i prije prijelaza) gleda se na površini.
func upravaIzKnjige(ctx context.Context, tx *sql.Tx, racun string) (bool, error) {
	ids, err := idsOf(ctx, tx, `SELECT entity_id FROM record_versions
		WHERE entity = ? AND CASE WHEN json_valid(payload) THEN payload ->> '$.user_id' = ? END
		UNION SELECT id FROM duties WHERE user_id = ?`, EntityDuties, racun, racun)
	daje := false
	for _, id := range ids {
		if err == nil && !daje {
			daje, err = dajeUpravu(ctx, tx, id, racun)
		}
	}
	return daje, err
}

// dajeUpravu: potvrđena dužnost id daje računu upravu organizacije
func dajeUpravu(ctx context.Context, tx *sql.Tx, id, racun string) (bool, error) {
	_, mjerodavno, err := odlukeZaStanje(ctx, tx, EntityDuties, id)
	var prava string
	if err == nil && mjerodavno {
		var s stanjePrava
		s, err = stanjeDrugdje(ctx, tx, ogradePrava[EntityDuties], EntityDuties, id)
		prava = s.prava
	} else if err == nil {
		prava, _, err = pravaDuznostiSPovrsine(ctx, tx, id)
	}
	d := duznostIzPrava(prava)
	return d != nil && d.UserID.String() == racun && uprava(*d, satIsteka()), err
}

// racunJeCekao: računa na površini nema, a za njega je zapisana promjena prava.
// Dužnosti koje su stigle dok je čekao preskočene su (racunDuznostiCeka), pa se
// vraćaju s njim.
func racunJeCekao(ctx context.Context, tx *sql.Tx, id string) (bool, error) {
	var ceka bool
	err := tx.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM users WHERE id = ?)
		AND EXISTS (SELECT 1 FROM prava_na_potvrdi WHERE entity = ? AND entity_id = ?)`, id, EntityUsers, id).Scan(&ceka)
	return ceka, err
}
