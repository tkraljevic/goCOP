package web

import (
	"context"
	"log"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"
)

// Popis samo onih dnevnih listova koji nešto čekaju. Naslovna kaže koliko ih
// je („6 dnevnih listova čeka ovjeru”), a poveznica otvara baš te listove, iz
// svih godina, pa ih na popisu mora biti jednako.

// Što listovi čekaju, kako stoji u adresi (ceka=…)
const (
	cekaOvjeru  = "1"
	cekaParafu  = "parafa"  // parafu osobe koja gleda
	cekaPredaju = "predaja" // dan je prošao, a vodočuvar list nije predao
)

// natpisiCeka su natpisi uz kvačicu iznad knjiga
var natpisiCeka = map[string]string{
	cekaOvjeru:  "samo listovi koji čekaju ovjeru",
	cekaParafu:  "samo listovi koji čekaju tvoju parafu",
	cekaPredaju: "samo listovi koji nisu predani",
}

// najviseListova je koliko listova popis čita odjednom. Naslovna broji uz istu
// granicu, da brojevi budu isti.
const najviseListova = 4000

// izborPopisa čita iz adrese što je odabrano iznad knjiga. Bez godine se
// otvara tekuća, a listovi koji nešto čekaju pokazuju se iz svih godina.
func (d *VodocuvarPageData) izborPopisa(q url.Values, u *models.User) {
	if _, ima := natpisiCeka[q.Get("ceka")]; ima {
		d.Ceka = q.Get("ceka")
	}
	d.Godina, _ = strconv.Atoi(q.Get("godina")) // prazno ili neispravno je 0, a to je bez odabrane godine
	d.SveGodine = d.Godina == 0 && d.Ceka != ""
	d.Filtar = repository.FiltarListova{Sektor: q.Get("sektor"), Godina: d.Godina, Limit: najviseListova}
	if d.Godina == 0 {
		d.Godina = time.Now().In(models.Zagreb).Year()
	}
	if !d.SveGodine {
		d.Filtar.Godina = d.Godina
	}
	d.Filtar.AreaID, _ = strconv.Atoi(q.Get("podrucje")) // prazno ili neispravno je 0, a to su sva područja
	if _, ima := q["sektor"]; !ima {
		// zadano: sektor osobe po glavnom zaduženju
		if pd := u.PrimaryDuty(); pd != nil && pd.SectorID != nil {
			d.Filtar.Sektor = *pd.SectorID
		}
	}
}

// NatpisCeka je natpis uz kvačicu: što listovi čekaju, a bez odabira ovjeru
func (d VodocuvarPageData) NatpisCeka() string { return natpisiCeka[d.VrijednostCeka()] }

// VrijednostCeka je vrijednost kvačice u adresi
func (d VodocuvarPageData) VrijednostCeka() string {
	if d.Ceka == "" {
		return cekaOvjeru
	}
	return d.Ceka
}

// tudjiNisuProcitani piše na vrhu popisa kad se listovi ne daju pročitati
const tudjiNisuProcitani = "Dnevni listovi vodočuvara nisu pročitani, pa ih u knjigama nema, ni onih koji čekaju ovjeru."

// Što piše na vrhu popisa kad se vlastiti listovi ili područja u filtru ne
// daju pročitati
const (
	mojiNisuProcitani     = "Tvoji dnevni listovi sada se ne mogu prikazati. To ne znači da su obrisani."
	podrucjaNisuProcitana = "Branjena područja za filtar nisu pročitana."
)

// javiNeprocitano dodaje na vrh popisa što se nije dalo pročitati. Tko vidi
// samo svoju knjigu nema filtar, pa ga se područja ne tiču, a uz poruku o
// vlastitim listovima ne treba mu ni ona o tuđima.
func (d *VodocuvarPageData) javiNeprocitano() {
	var poruke []string
	if d.MojiNisuProcitani {
		poruke = append(poruke, mojiNisuProcitani)
	}
	if d.TudjiNisuProcitani && !(d.SamoMoj && d.MojiNisuProcitani) {
		poruke = append(poruke, tudjiNisuProcitani)
	}
	if d.PodrucjaNisuProcitana && !d.SamoMoj {
		poruke = append(poruke, podrucjaNisuProcitana)
	}
	if poruke = append(poruke, d.Neprocitano...); len(poruke) > 0 {
		d.ErrorMessage = strings.TrimSpace(d.ErrorMessage + " " + strings.Join(append(poruke, ucitajPonovno), " "))
	}
}

// procitajMoje čita vlastite listove osobe koja vodi dnevnik
func (d *VodocuvarPageData) procitajMoje(ctx context.Context, s *service.VodocuvarService, u *models.User) {
	if !d.VodiDnevnik {
		return
	}
	var err error
	if d.Moji, err = s.Moji(ctx, u, d.Godina); err != nil {
		d.MojiNisuProcitani = true
		log.Printf("popis vlastitih listova: %v", err)
	}
}

// procitajPodrucja čita branjena područja odabranog sektora za filtar
func (d *VodocuvarPageData) procitajPodrucja(users *service.UserService) {
	if d.Filtar.Sektor == "" {
		return
	}
	var err error
	if d.Podrucja, err = users.ListAreas(d.Filtar.Sektor); err != nil {
		d.PodrucjaNisuProcitana = true
		log.Printf("filtar područja: %v", err)
	}
}

// procitajTudje čita tuđe listove za knjige na popisu. Kad se ne daju
// pročitati, stranica to kaže: uz prazne knjige bez poruke izgledalo bi da
// nijedan list ne čeka.
func (d *VodocuvarPageData) procitajTudje(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions) {
	listovi, err := tudjiListovi(ctx, s, perms, d.Filtar, d.Ceka)
	if err != nil {
		d.TudjiNisuProcitani = true
		log.Printf("popis dnevnih listova: %v", err)
	}
	d.Tudji = listovi
}

// tudjiListovi su tuđi listovi po izboru iznad knjiga, najnoviji prvi. Listove
// koji čekaju parafu ili predaju nalazi isti račun kao za Naslovnu.
func tudjiListovi(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions, f repository.FiltarListova, ceka string) ([]models.VodocuvarskiList, error) {
	switch ceka {
	case cekaOvjeru:
		f.CekaPotvrdu = true
	case cekaParafu:
		return s.CekajuParafu(ctx, perms, f)
	case cekaPredaju:
		l, err := s.NepredaniUSektoru(ctx, perms, f.Sektor)
		l = slices.DeleteFunc(l, func(x models.VodocuvarskiList) bool {
			return f.AreaID > 0 && x.AreaID != f.AreaID || f.Godina > 0 && godinaLista(x) != f.Godina
		})
		slices.SortStableFunc(l, func(a, b models.VodocuvarskiList) int { return b.Datum.Compare(a.Datum) })
		return l, err
	}
	return s.Tudji(ctx, perms, f)
}
