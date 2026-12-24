package web

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"gocop/internal/models"
	"gocop/internal/pdfw"
	"gocop/internal/potpis"
	"gocop/internal/service"
)

// potpisiIzvornika su potpisi u izvorniku lista, za prikaz na stranici
type potpisiIzvornika struct {
	Ima     bool // izvornik postoji
	Potpisi []potpis.Potpis
	// NijeOvdje: izvornik postoji, ali PDF nije na ovom računalu, pa se
	// potpisi ne mogu provjeriti (models.IzvornikLista.NijeOvdje)
	NijeOvdje bool
	// BezPredaje i BezOvjere: potpis je upisan na list, ali nije u PDF-u
	// (manjkaUIzvorniku); Ponovno: gledatelj ga smije dovršiti
	BezPredaje, BezOvjere, Ponovno bool
}

// porukaPDFNijeOvdje: izvornik lista postoji, a PDF nije na ovom računalu.
// Ne obećava da će PDF stići: uz pretplatu bez PDF-ova ne stiže nikad, a
// otpušten nakon roka ne traži se ponovno.
const porukaPDFNijeOvdje = "PDF lista nije otvoren: na ovom računalu nema izvornika lista, PDF-a kakav je predan. " +
	"Otvori ga na računalu na kojem je list predan ili koje prati PDF-ove vodočuvarskog dnevnika."

// simulacijaKljuca javlja potpisuje li se simuliranim ključem: gleda se
// tuđim očima, u tom pogledu nastaju i upisi i opcija je uključena. Bez
// upisa (prekidač isključen ili gledani račun isključen) predaje ni ovjere
// nema, pa se simulacija ne najavljuje.
func (h *VodocuvarHandler) simulacijaKljuca(r *http.Request) bool {
	upisi, _ := r.Context().Value(contextKeyUpisiTudjim).(bool)
	if !upisi || h.opcije == nil || h.potpis == nil || h.potpis() == nil {
		return false
	}
	return h.opcije(r.Context()).SimulacijaKljuca
}

// potpisnikZa otključava ključ osobe kad ga ima; bez ključa vraća nil, pa
// se list predaje odnosno ovjerava bez elektroničkog potpisa. Ključ koji se
// ne da pročitati nije isto što i ključ kojeg nema: tada stane. Tuđim očima
// uz uključenu simulaciju daje jednokratni simulirani ključ, bez lozinke.
func (h *VodocuvarHandler) potpisnikZa(r *http.Request, u *models.User, lozinka string) (*potpis.Potpisnik, error) {
	if h.potpis == nil {
		return nil, nil
	}
	ctx := r.Context()
	ps := h.potpis()
	if ps == nil {
		return nil, nil
	}
	if h.simulacijaKljuca(r) {
		return ps.Simulirani(ctx, u)
	}
	// Gledanje tuđim očima služi provjeri prikaza i ovlasti, ali ne smije
	// stvoriti zapis da je promatrana osoba nešto potpisala. Njezin pravi ključ
	// ne otključavamo ni kad ga ima: za testno potpisivanje administrator mora
	// izričito uključiti simulaciju, koja potpis i PDF vidljivo označava kao
	// bezvrijedne.
	if viewing, _ := ctx.Value(contextKeyViewing).(bool); viewing {
		return nil, fmt.Errorf("gledanjem tuđim očima nije dopušteno potpisivanje; za test uključi Simulaciju ključa u postavkama")
	}
	if k, err := ps.Zapis(ctx, u.ID.String()); err != nil || k == nil {
		return nil, err
	}
	if lozinka == "" {
		return nil, fmt.Errorf("upiši lozinku: njome otključavaš svoj potpisni ključ")
	}
	return otkljucajUzOgranicenje(ctx, u, func() (*potpis.Potpisnik, error) { return ps.Potpisnik(ctx, u, lozinka) })
}

// otkljucajUzOgranicenje otključava potpisni ključ lozinkom računa uz
// ograničenje krivih upisa (ratelimit.go): ključ je zaključan lozinkom, pa bi
// inače svaki potpis bio proročište za njezino pogađanje
func otkljucajUzOgranicenje(ctx context.Context, u *models.User, otkljucaj func() (*potpis.Potpisnik, error)) (*potpis.Potpisnik, error) {
	var p *potpis.Potpisnik
	err := uzGranicuPonovne(kljuceviLozinkeRacuna(ctx, u.ID.String()), func() (err error) {
		p, err = otkljucaj()
		return err
	})
	return p, err
}

// dodatakPotpisa slaže polje potpisa s izgledom bloka na mjestu koje list
// ostavlja; kad potpisnika nema, dodatak je pečat s istim izgledom
func (h *VodocuvarHandler) dodatakPotpisa(m mjestaPotpisa, x float64, l *models.VodocuvarskiList, ime string, kad time.Time, kod, razlog, oznakaBezKljuca string, sken *models.PotpisSlika, p *potpis.Potpisnik) pdfw.Dodatak {
	list := fmt.Sprintf("list %03d/%d", l.Broj, l.Datum.In(models.Zagreb).Year())
	k := kad
	simulacija := p != nil && p.Simulacija
	if simulacija {
		razlog = "SIMULACIJA potpisa (testiranje, bezvrijedno): " + razlog
	}
	dod := pdfw.Dodatak{
		Stranica: m.stranica, X: x, Y: m.y, W: m.w, H: m.h,
		Crtaj: func(d *pdfw.Doc) {
			naslov := "ELEKTRONIČKI POTPISANO U goCOP-u"
			if p == nil {
				// pečat bez ključa nije potpis, nego oznaka ovjere
				naslov = oznakaBezKljuca
			}
			crtajPotpisListaNaslovom(d, 0, 0, m.w, naslov, ime, &k, list, kod, l.Cvor, sken, true, simulacija)
		},
		Ime: ime, Razlog: razlog + " " + list, Mjesto: l.Cvor, Kad: kad,
	}
	if simulacija {
		// Cijela stranica je izgled potpisnog polja: tako je veliki pečat dio
		// samog vidljivog PAdES potpisa i nijedan PDF čitač ga ne može sakriti
		// kao običnu bilješku. Ostatak izgleda je proziran.
		dod.X, dod.Y, dod.W, dod.H = 0, 0, pdfw.A4W, pdfw.A4H
		dod.Crtaj = func(d *pdfw.Doc) {
			const naslov = "SIMULACIJA · BEZVRIJEDNO"
			const opis = "potpis simuliranim ključem · samo za testiranje"
			y := d.H/2 - 18
			x1, x2, y1, y2 := 38.0, d.W-38, y-38, y+44
			d.CrtaBoja(x1, y1, x2, y1, 1.2, crvena)
			d.CrtaBoja(x2, y1, x2, y2, 1.2, crvena)
			d.CrtaBoja(x2, y2, x1, y2, 1.2, crvena)
			d.CrtaBoja(x1, y2, x1, y1, 1.2, crvena)
			d.TekstBoja((d.W-pdfw.SirinaTeksta(naslov, 27, true))/2, y, 27, true, naslov, crvena)
			d.TekstBoja((d.W-pdfw.SirinaTeksta(opis, 14, false))/2, y+28, 14, false, opis, crvena)
			crtajPotpisLista(d, x, m.y, m.w, ime, &k, list, kod, l.Cvor, sken, true, true)
		}
	}
	return dod
}

// potpisiIzvornik dodaje vidljivi blok i potpisuje PDF kad postoji ključ
func potpisiIzvornik(pdf []byte, p *potpis.Potpisnik, dod pdfw.Dodatak) ([]byte, error) {
	if p == nil {
		return pdfw.Dodaj(pdf, dod)
	}
	return p.PotpisiPDF(pdf, dod)
}

// izvornikPredaje sastavlja PDF predanog lista: vodočuvar ga potpiše svojim
// ključem ako ga ima, inače blok stoji nacrtan; mjesto rukovoditelja ostaje
// prazno za ovjeru. potpisano je trenutak samog potpisa: kad se list potpisuje
// ponovno, kasniji je od predaje.
func (h *VodocuvarHandler) izvornikPredaje(ctx context.Context, s *service.VodocuvarService, l *models.VodocuvarskiList, p *potpis.Potpisnik, potpisano time.Time) error {
	if l.PredanoAt == nil {
		return nil
	}
	area := h.podrucje(ctx, l)
	otisci := h.otisakPotpisnika(ctx, l.UserID, p)
	pdf, m := pdfLista(l, models.Terms(), area, otisci, crtanjeBlokova{vodocuvar: p == nil, rukovoditelj: !l.Potvrden()}, PrilogListaPDF{Slike: h.priloziLista(ctx, s, l)})
	if p != nil {
		dod := h.dodatakPotpisa(m, m.xVodocuvar, l, l.Ime, *l.PredanoAt, l.KodPredaje(), razlogPredaje, oznakaPredaje, otisci[l.UserID], p)
		dod.Kad = potpisano
		var err error
		pdf, err = potpisiIzvornik(pdf, p, dod)
		if err != nil {
			return err
		}
	}
	return s.SpremiIzvornik(ctx, l.ID, pdf)
}

// izvornikOvjere dodaje ovjeru rukovoditelja na izvornik predaje, kao
// dodatak na iste bajtove pa potpis vodočuvara vrijedi i dalje; bez
// izvornika predaje list se iscrta iznova. Izvornik koji postoji, a nije
// ovdje, ne crta se iznova: novi izvornik bi zamijenio potpisani na svim
// računalima. s.Ovjeri zato takvu ovjeru odbije prije upisa.
func (h *VodocuvarHandler) izvornikOvjere(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions, l *models.VodocuvarskiList, p *potpis.Potpisnik, potpisano time.Time) error {
	if l.PotvrdenoAt == nil {
		return nil
	}
	area := h.podrucje(ctx, l)
	otisci := h.otisakPotpisnika(ctx, l.PotvrdioID, p)
	var pdf []byte
	var m mjestaPotpisa
	iz, err := s.Izvornik(ctx, perms, l.ID)
	if err != nil {
		return err
	}
	if iz.NijeOvdje() {
		return service.ErrIzvornikNijeOvdje
	}
	if iz != nil && len(iz.PDF) > 0 {
		pdf = iz.PDF
		_, m = pdfLista(l, models.Terms(), area, otisci, crtanjeBlokova{vodocuvar: true, rukovoditelj: false}, PrilogListaPDF{Slike: h.priloziLista(ctx, s, l)})
	} else {
		pdf, m = pdfLista(l, models.Terms(), area, otisci, crtanjeBlokova{vodocuvar: true, rukovoditelj: false}, PrilogListaPDF{Slike: h.priloziLista(ctx, s, l)})
	}
	dod := h.dodatakPotpisa(m, m.xRuk, l, l.Potvrdio, *l.PotvrdenoAt, l.KodOvjere(), razlogOvjere, oznakaOvjere, otisci[l.PotvrdioID], p)
	dod.Kad = potpisano
	pdf, err = potpisiIzvornik(pdf, p, dod)
	if err != nil {
		return err
	}
	return s.SpremiIzvornik(ctx, l.ID, pdf)
}

func (h *VodocuvarHandler) podrucje(ctx context.Context, l *models.VodocuvarskiList) *models.Area {
	if org := h.org(); org != nil && l.AreaID > 0 {
		a, _ := org.GetArea(ctx, l.AreaID)
		return a
	}
	return nil
}

// provjeriIzvornik provjerava potpise u izvorniku lista za prikaz. Izvornik
// koji se ne da pročitati ne javlja se kao da ga nema.
func (h *VodocuvarHandler) provjeriIzvornik(ctx context.Context, s *service.VodocuvarService, perms *models.UserPermissions, u *models.User, l *models.VodocuvarskiList) potpisiIzvornika {
	iz, err := s.Izvornik(ctx, perms, l.ID)
	if err != nil {
		return potpisiIzvornika{}
	}
	bezPredaje, bezOvjere := manjkaUIzvorniku(l, iz)
	svojuPredaju, svojuOvjeru := potpisujePonovno(ctx, u, l, bezPredaje, bezOvjere)
	if iz == nil {
		return potpisiIzvornika{BezPredaje: bezPredaje, BezOvjere: bezOvjere, Ponovno: svojuPredaju || svojuOvjeru}
	}
	if iz.NijeOvdje() {
		return potpisiIzvornika{Ima: true, NijeOvdje: true}
	}
	out := potpisiIzvornika{Ima: true, BezPredaje: bezPredaje, BezOvjere: bezOvjere, Ponovno: svojuPredaju || svojuOvjeru}
	if h.potpis != nil {
		if ps := h.potpis(); ps != nil {
			out.Potpisi = ps.Provjeri(ctx, iz.PDF)
		}
	}
	return out
}
