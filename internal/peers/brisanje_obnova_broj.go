package peers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"gocop/internal/ledger"
)

// uskladaObnove bilježi promjenu broja obrisanih i preostalih zapisa koju
// uzrokuje obnova vlastitih (obnoviVlastite) nakon koraka brisanja tablica.
type uskladaObnove struct {
	tablica string
	uklanja bool
}

// izvediKorake provodi korake brisanja tablica površine i vraća broj
// obrisanih redaka po tablici.
func izvediKorake(ctx context.Context, tx *sql.Tx, b *Brisanje, koraci []KorakBrisanja, args []any, obrisi bool) (map[string]int, error) {
	obrisanoPoTablici := map[string]int{}
	for _, k := range koraci {
		obrisano, ostaje, err := k.izvedi(ctx, tx, args, obrisi)
		if err != nil {
			return nil, fmt.Errorf("brisanje kanala %s iz %s: %w", b.Kanal, k.Tablica, err)
		}
		b.Zapisa += obrisano
		b.OstajeZapisa += ostaje
		obrisanoPoTablici[k.Tablica] += obrisano
	}
	return obrisanoPoTablici, nil
}

// dovrsiBrisanjeKnjige broji nepregledane ispravke i provodi ili broji
// brisanje tuđih verzija te rupa kanala u knjizi.
func (s *Service) dovrsiBrisanjeKnjige(ctx context.Context, tx *sql.Tx, b *Brisanje, v *vlastitoKanala, obrisi bool) error {
	b.VracaSeZapisa = v.vracaSe
	var err error
	if b.Nepregledanih, err = s.rec.NepregledanihUKanalu(ctx, tx, b.Kanal); err != nil {
		return err
	}
	b.Verzija, b.OstajeVerzija, err = s.rec.PurgeChannel(ctx, tx, b.Kanal, obrisi)
	if !obrisi {
		b.OstajeVerzija += len(v.spomenici) + v.drugih // još nisu upisani
	}
	return errors.Join(err, obrisiRupeKanala(ctx, tx, b.Kanal, s.rec.Cvor(), obrisi))
}

// planUskladeObnove prije brisanja tablica površine određuje koje će zapise
// obnova vlastitih naknadno ukloniti ili vratiti pod matičnu oznaku umjesto
// dvojnika.
func (s *Service) planUskladeObnove(ctx context.Context, tx *sql.Tx, kanal string, koraci []KorakBrisanja, args []any, v *vlastitoKanala) ([]uskladaObnove, error) {
	if len(v.obnova) == 0 || len(koraci) == 0 {
		return nil, nil
	}
	poTablici := koraciPoTablici(koraci)
	oblik, najvisa := ledger.OznakeGranice(ledger.Sada())
	uGranicama := []any{sql.Named("kanal", kanal), sql.Named("cvor", s.rec.Cvor()), sql.Named("oblik", oblik), sql.Named("najvisa", najvisa)}
	var out []uskladaObnove
	for _, z := range v.obnova {
		k, ima := poTablici[z.entitet]
		if !ima {
			continue
		}
		u, treba, err := s.uskladaZaZapis(ctx, tx, k, args, uGranicama, v, z)
		if err != nil {
			return nil, err
		}
		if treba {
			out = append(out, u)
		}
	}
	return out, nil
}

// koraciPoTablici indeksira korake brisanja po imenu tablice površine.
func koraciPoTablici(koraci []KorakBrisanja) map[string]KorakBrisanja {
	out := make(map[string]KorakBrisanja, len(koraci))
	for _, k := range koraci {
		out[k.Tablica] = k
	}
	return out
}

// uskladaZaZapis provjerava mijenja li obnova zapis z na površini: vraća
// true kad ga obnova uklanja s površine ili vraća pod matičnu oznaku umjesto
// dvojnika.
func (s *Service) uskladaZaZapis(ctx context.Context, tx *sql.Tx, k KorakBrisanja, args, uGranicama []any, v *vlastitoKanala, z zapisKnjige) (uskladaObnove, bool, error) {
	nakon, obrisana, err := kojaOstaje(ctx, tx, zadnjaKojaOstaje, z, append(slices.Clone(uGranicama), sql.Named("entitet", z.entitet), sql.Named("id", z.id)))
	if err != nil {
		return uskladaObnove{}, false, err
	}
	naPovrsini, err := zapisNaPovrsini(ctx, tx, k, args, z.id)
	if err != nil {
		return uskladaObnove{}, false, err
	}
	if v.nestajeObnovom(z, obrisana) {
		return uskladaObnove{tablica: k.Tablica, uklanja: true}, naPovrsini, nil
	}
	if !naPovrsini && s.seliSDvojnika(v, z, nakon) {
		return uskladaObnove{tablica: k.Tablica}, true, nil
	}
	return uskladaObnove{}, false, nil
}

// nestajeObnovom javlja hoće li obnova ukloniti zapis s površine jer mu je
// završno stanje u knjizi potpuni spomenik.
func (v *vlastitoKanala) nestajeObnovom(z zapisKnjige, obrisana bool) bool {
	return !v.djelomicni[z] && (v.spomenici[z] || obrisana)
}

// seliSDvojnika javlja pripada li zapis entitetu UvijekObnovi koji ima živu
// vlastitu verziju u knjizi, a nije povrat obrisanog.
func (s *Service) seliSDvojnika(v *vlastitoKanala, z zapisKnjige, nakon string) bool {
	return nakon != "" && !v.vracaSeZapisi[z] && slices.Contains(s.prijavaBrisanja().UvijekObnovi, z.entitet)
}

// zapisNaPovrsini javlja postoji li u tablici koraka redak zadanog ključa
// koji ulazi u kanal i zadovoljava uvjet ostajanja.
func zapisNaPovrsini(ctx context.Context, tx *sql.Tx, k KorakBrisanja, args []any, id string) (bool, error) {
	var ima bool
	upit := "SELECT EXISTS (SELECT 1 FROM " + k.Tablica + " WHERE " + k.stupacOznake() + " = @zapis_id AND (" + k.UKanalu + ") AND (" + k.Ostaje + "))"
	err := tx.QueryRowContext(ctx, upit, append(slices.Clone(args), sql.Named("zapis_id", id))...).Scan(&ima)
	return ima, err
}

// primijeniUskladeObnove usklađuje brojeve obrisanih i preostalih zapisa s
// promjenama koje nakon brisanja tablica napravi obnova vlastitih.
func primijeniUskladeObnove(b *Brisanje, usklade []uskladaObnove, obrisanoPoTablici map[string]int) {
	for _, u := range usklade {
		if u.uklanja {
			b.Zapisa++
			b.OstajeZapisa--
			continue
		}
		if obrisanoPoTablici[u.tablica] > 0 {
			obrisanoPoTablici[u.tablica]--
			b.Zapisa--
			b.OstajeZapisa++
		}
	}
}
