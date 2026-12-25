package web

import (
	"context"
	"log"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Upozorenje na nepredane listove (Odluke (11. 10. 2026.)): vodočuvar na
// početnoj stranici i u svom dnevniku vidi dane čije dnevne listove nije
// potpisao i predao, a dan im je prošao, svaki s poveznicom na list
// (service.NepredaniListovi). Predložak je „nepredaniListovi” u base.html.

// najviseNepredanihDana je koliko se dana u upozorenju nabraja; za ostale
// stoji „i još N dana”
const najviseNepredanihDana = 5

// UpozorenjeNepredanih je upozorenje vodočuvaru na dnevne listove koje nije
// potpisao i predao
type UpozorenjeNepredanih struct {
	Ukupno int
	Dani   []DanNepredanog // prvih najviseNepredanihDana, redom dana
	Jos    int             // koliko ih ima iza nabrojanih
	// Listovi iz prošle godine: Godina je ta godina, a Rok do kada se
	// predaju, npr. „15. siječnja 2027.”; bez njih 0 i prazno. JosGodina je
	// godina knjige u kojoj su dani iza nabrojanih, kad to nije tekuća.
	Godina    int
	Rok       string
	JosGodina int
	// BezKnjige: zaduženje vodočuvara je prestalo, pa osoba otvara samo ove
	// listove, a „još N dana” nema kamo voditi
	BezKnjige bool
	// Zatvoren: uz to je administrator računu sakrio dnevnik, pa se ni ovi
	// listovi ne otvaraju
	Zatvoren bool
	// Necitljivo: listovi se sada ne daju pročitati, pa se ne zna ima li ih
	Necitljivo bool
}

// DanNepredanog je jedan dan u nabrajanju, s poveznicom na list
type DanNepredanog struct {
	Prije string // ispred datuma: ništa, zarez ili „i”
	ID    string
	Dan   string // „8. 10.”, a kad je dan samo jedan „četvrtak, 8. 10.”
}

// upozorenjeNepredanih slaže upozorenje iz nepredanih listova, redom dana;
// nil kad ih nema
func upozorenjeNepredanih(listovi []models.VodocuvarskiList) *UpozorenjeNepredanih {
	if len(listovi) == 0 {
		return nil
	}
	nabrojani := listovi[:min(len(listovi), najviseNepredanihDana)]
	u := &UpozorenjeNepredanih{Ukupno: len(listovi), Jos: len(listovi) - len(nabrojani)}
	for i, l := range nabrojani {
		u.Dani = append(u.Dani, DanNepredanog{Prije: razdjelnikDana(i, len(nabrojani), u.Jos), ID: l.ID, Dan: l.DatumKratko()})
	}
	// dan u tjednu samo uz jedan datum: u nabrajanju bi se zarezi pomiješali
	if len(listovi) == 1 {
		u.Dani[0].Dan = listovi[0].DanUTjednu() + ", " + u.Dani[0].Dan
	}
	return u
}

// dodajRok upisuje do kada se predaju listovi iz prošle godine, kad ih među
// nepredanima ima; uPredaji javlja je li to prošla godina kojoj rok nije
// prošao (service.ProslaUPredaji). Popis bez godine otvara tekuću knjigu, pa
// poveznica na ostale dane nosi godinu kad su iz prošle.
func (u *UpozorenjeNepredanih) dodajRok(listovi []models.VodocuvarskiList, uPredaji func(godina int) bool) {
	if u == nil {
		return
	}
	g := godinaLista(listovi[0])
	if !uPredaji(g) {
		return
	}
	u.Godina, u.Rok = g, service.RokKnjigeTekst(g)
	if u.Jos > 0 && godinaLista(listovi[len(u.Dani)]) == g {
		u.JosGodina = g
	}
}

// godinaLista je godina knjige u kojoj je list
func godinaLista(l models.VodocuvarskiList) int { return l.Datum.In(models.Zagreb).Year() }

// razdjelnikDana stoji ispred i-tog od n nabrojanih datuma: zarez, a ispred
// zadnjeg „i” kad iza njega ne slijedi „i još …”
func razdjelnikDana(i, n, jos int) string {
	switch {
	case i == 0:
		return ""
	case i == n-1 && jos == 0:
		return " i "
	}
	return ", "
}

// nepredaniZa je upozorenje osobi na njezine nepredane listove; nil kad ih
// nema ili kad dnevnik nije spreman. Kad se listovi ne daju pročitati, a osoba
// ih može imati, upozorenje to kaže: kome je zaduženje prestalo, do svojih
// listova drugog puta nema. otvaraDokumente javlja vidi li osoba modul u kojem
// je dnevnik; vodočuvar svoj otvara i bez njega.
func nepredaniZa(ctx context.Context, s *service.VodocuvarService, u *models.User, otvaraDokumente bool) *UpozorenjeNepredanih {
	if s == nil {
		return nil
	}
	var stari []models.VodocuvarskiList
	listovi, err := s.NepredaniListovi(ctx, u)
	if err == nil && len(listovi) > 0 {
		stari, err = s.StariListovi(ctx, u)
	}
	if err != nil {
		return necitljiviNepredani(s, u, err)
	}
	out := upozorenjeNepredanih(listovi)
	out.dodajRok(listovi, s.ProslaUPredaji)
	if out == nil || service.VodiDnevnik(u) {
		return out
	}
	out.BezKnjige = true
	out.Zatvoren = !(otvaraDokumente && u.VidiVodocuvarskiDnevnik()) && len(stari) == 0
	return out
}

// necitljiviNepredani je upozorenje kad se nepredani listovi ne daju pročitati;
// nil osobi koja vodočuvar nije bila
func necitljiviNepredani(s *service.VodocuvarService, u *models.User, err error) *UpozorenjeNepredanih {
	log.Printf("nepredani dnevni listovi: %v", err)
	if !s.VodioDnevnik(u) {
		return nil
	}
	return &UpozorenjeNepredanih{Necitljivo: true}
}
