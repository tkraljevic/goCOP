package web

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Što piše na stranicama dnevnika kad se zadaci, vodočuvari ili dvostruki
// listovi ne daju pročitati. Bez toga bi izgledalo kao da ih nema.
const (
	zadaciNisuProcitani       = "Zadaci uz knjige sada se ne mogu prikazati. To ne znači da ih nema."
	zadaciUzListNisuProcitani = "Popis zadataka ispod lista sada se ne može prikazati. To ne znači da zadataka nema."
	vodocuvariNisuProcitani   = "Popis vodočuvara sada se ne može prikazati, pa ne možeš zadati zadatak ni upisati bilješku."
	vodocuvariNisuUKalendaru  = "Popis vodočuvara sada se ne može prikazati, pa ne možeš odabrati vodočuvara ni zadati zadatak."
	dvostrukiNisuProcitani    = "Program nije mogao provjeriti ima li dvostrukih dnevnih listova."
	istiBrojeviNisuProcitani  = "Program nije mogao provjeriti ima li listova s istim brojem."
	drugiListoviNisuProcitani = "Program nije mogao provjeriti je li za isti dan predan i drugi list."
	ucitajPonovno             = "Učitaj stranicu ponovno."
	spremiPaUcitaj            = "Prvo spremi list, pa učitaj stranicu ponovno."
)

// biraVodocuvare javlja ima li osoba dužnost po kojoj bi mogla birati
// vodočuvare. Tko je samo vodočuvar popis nikad ne vidi, pa ga se ne tiče ni
// da nije pročitan.
func biraVodocuvare(perms *models.UserPermissions) bool {
	return perms != nil && (perms.IsGlobalAdmin || slices.ContainsFunc(models.VazecaZaduzenja(perms.User.Duties, time.Now()),
		func(d models.Duty) bool { return d.Role != models.RoleWaterGuard }))
}

// nijeProcitano pamti poruku za vrh stranice, svaku jednom, i upisuje grešku u
// zapisnik. Bez greške ne radi ništa.
func (d *VodocuvarPageData) nijeProcitano(poruka string, err error) {
	if err == nil {
		return
	}
	log.Printf("vodočuvarski dnevnik: %s %v", poruka, err)
	if !slices.Contains(d.Neprocitano, poruka) {
		d.Neprocitano = append(d.Neprocitano, poruka)
	}
}

// javiUzList dodaje na vrh lista što nije pročitano. Na vraćenom obrascu nema
// savjeta da se stranica učita ponovno, a dok se list piše prvo ga treba
// spremiti, jer bi upisano inače nestalo.
func (d *VodocuvarPageData) javiUzList() {
	if len(d.Neprocitano) == 0 {
		return
	}
	poruke := append([]string{d.ErrorMessage}, d.Neprocitano...)
	switch {
	case d.Vracen:
	case d.Moj && !d.List.Zakljucen():
		poruke = append(poruke, spremiPaUcitaj)
	default:
		poruke = append(poruke, ucitajPonovno)
	}
	d.ErrorMessage = strings.TrimSpace(strings.Join(poruke, " "))
}

// procitajVodocuvare čita vodočuvare kojima se zadaje, po odabranom sektoru i
// području, i vraća one u čije se knjige upisuje bilješka
func (d *VodocuvarPageData) procitajVodocuvare(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions) []models.User {
	svi, err := s.Vodocuvari(ctx, perms)
	zaBiljesku, errBiljeska := s.VodocuvariZaBiljesku(ctx, perms)
	d.Vodocuvari = uOdabiru(svi, d.Filtar)
	if errors.Is(err, service.ErrStanjeObraneNeprocitano) {
		log.Printf("vodočuvarski dnevnik: provjera obrane za zadatke: %v", err)
		d.ZadatakNeprovjerljiv = true
		err = nil
	}
	if err = errors.Join(err, errBiljeska); biraVodocuvare(perms) {
		d.nijeProcitano(vodocuvariNisuProcitani, err)
		d.VodocuvariNisuProcitani = err != nil
	}
	return zaBiljesku
}

// procitajOtvoreneZadatke čita otvorene zadatke uz svaku knjigu na popisu
func (d *VodocuvarPageData) procitajOtvoreneZadatke(ctx context.Context, s *service.VodocuvarService) {
	for i := range d.Knjige {
		zadaci, err := s.Zadaci(ctx, d.Knjige[i].UserID)
		d.nijeProcitano(zadaciNisuProcitani, err)
		for _, z := range zadaci {
			if z.Otvoren() {
				d.Knjige[i].Zadaci = append(d.Knjige[i].Zadaci, z)
			}
		}
	}
}

// procitajDvostruke čita dvostruke listove za popis i oznake uz listove
func (d *VodocuvarPageData) procitajDvostruke(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions) {
	var err error
	d.Dvostruki, err = s.DvostrukiListovi(ctx, perms)
	d.nijeProcitano(dvostrukiNisuProcitani, err)
	d.Dvojnici, err = s.OznakeDvostrukih(ctx)
	d.nijeProcitano(dvostrukiNisuProcitani, err)
}

// procitajIsteBrojeve čita skupine listova s istim rednim brojem i raspoređuje
// ih u vlastitu knjigu i knjige vodočuvara na stranici
func (d *VodocuvarPageData) procitajIsteBrojeve(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions) {
	svi, err := s.IstiBrojeviListova(ctx, perms)
	if err != nil {
		d.nijeProcitano(istiBrojeviNisuProcitani, err)
		return
	}
	d.raspodijeliIsteBrojeve(svi)
}

// raspodijeliIsteBrojeve razvrstava skupine istih brojeva u vlastitu knjigu i
// u pojedine knjige vodočuvara za odabranu godinu (ili sve godine)
func (d *VodocuvarPageData) raspodijeliIsteBrojeve(svi []service.IstiBrojLista) {
	for _, g := range svi {
		if d.istiBrojMojeKnjige(g) {
			d.MojiIstiBrojevi = append(d.MojiIstiBrojevi, g)
		}
		if d.SveGodine || g.Godina == d.Godina {
			dodajIstiBrojKnjizi(d.Knjige, g)
		}
	}
}

// istiBrojMojeKnjige javlja pripada li skupina g vlastitoj knjizi odabrane godine
func (d *VodocuvarPageData) istiBrojMojeKnjige(g service.IstiBrojLista) bool {
	return d.VodiDnevnik && d.CurrentUser != nil && g.UserID == d.CurrentUser.ID.String() && g.Godina == d.Godina
}

// dodajIstiBrojKnjizi pridružuje skupinu istog broja odgovarajućoj knjizi
func dodajIstiBrojKnjizi(knjige []KnjigaVodocuvara, g service.IstiBrojLista) {
	for i := range knjige {
		if knjige[i].UserID == g.UserID {
			knjige[i].IstiBrojevi = append(knjige[i].IstiBrojevi, g)
		}
	}
}

// procitajUzList čita što na stranici lista stoji uz sam list: druge predane
// listove istog dana, druge listove s istim brojem i zadatke vodočuvara, koje
// vidi tko čita knjigu
func (d *VodocuvarPageData) procitajUzList(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions) {
	var err error
	d.DrugiPredani, err = s.DrugiPredani(ctx, d.List)
	d.nijeProcitano(drugiListoviNisuProcitani, err)
	d.DrugiSIstimBrojem, err = s.DrugiSIstimBrojem(ctx, perms, d.List)
	d.nijeProcitano(istiBrojeviNisuProcitani, err)
	d.Stari = d.Moj && !d.CurrentUser.VidiVodocuvarskiDnevnik()
	if s.SmijeVidjeti(perms, d.List) || d.Moj && !d.Stari {
		d.ZadaciOsobe, err = s.Zadaci(ctx, d.List.UserID)
		d.nijeProcitano(zadaciUzListNisuProcitani, err)
	}
	d.javiUzList()
}

// javiVodocuvare dodaje na vrh kalendara da popis vodočuvara nije pročitan
func (d *KalendarData) javiVodocuvare(err error) {
	if err == nil {
		return
	}
	log.Printf("kalendar zadataka, vodočuvari: %v", err)
	d.VodocuvariNisuProcitani = true
	if errors.Is(err, service.ErrStanjeObraneNeprocitano) {
		d.ZadatakNeprovjerljiv = true
		return
	}
	if biraVodocuvare(d.Permissions) {
		d.ErrorMessage = strings.TrimSpace(d.ErrorMessage + " " + vodocuvariNisuUKalendaru + " " + ucitajPonovno)
	}
}

// karticaZadatakaOsobe je kartica zadataka vodočuvara na Naslovnoj
func karticaZadatakaOsobe(ctx context.Context, s *service.VodocuvarService, u *models.User, sad time.Time) KarticaNaslovne {
	zadaci, err := s.Zadaci(ctx, u.ID.String())
	if err != nil {
		log.Printf("Naslovna, zadaci vodočuvara: %v", err)
		return nedostupna(kZadaci, "Zadaci trenutačno nisu dostupni.")
	}
	return karticaZadataka(zadaci, sad)
}
