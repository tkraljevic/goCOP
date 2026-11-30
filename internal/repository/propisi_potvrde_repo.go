package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"gocop/internal/models"
	"gocop/internal/propisi"
)

// Potvrde članaka (izvedba stanja, 30. 11. 2026.): za svaki dio propisa koji
// izmjena dira administrator potvrdi ili ispravi prijedlog programa. Sprema
// se samo potvrda, cijeli zapis po dijelu i izmjeni, u zajedničkom kanalu
// kao propis i izmjena. Stanje propisa slaže se iz potvrda
// (propisi.SloziStanje) i ne sprema se posebno.
//
// Potvrda se oslanja na propis i na izmjenu (vezaPotvrdePropisa,
// vezaPotvrdeIzmjene): uklonjen propis ili uklonjena izmjena odnosi i
// potvrde, na ovom računalu spomenicima, a na drugima primjenom spomenika
// (brisanje ima prednost, Odluke (13. 10. 2026.)).

// EntityPropisiPotvrde su potvrde članaka propisa u knjizi verzija
const EntityPropisiPotvrde = "propisi_potvrde"

var (
	vezaPotvrdePropisa = vezaNaRoditelja{EntityPropisiPotvrde, "propis_id", EntityPropisi}
	vezaPotvrdeIzmjene = vezaNaRoditelja{EntityPropisiPotvrde, "izmjena_id", EntityPropisiIzmjene}
)

// ErrNemaIzmjenePropisa javlja da se potvrđuje dio izmjene koje nema
var ErrNemaIzmjenePropisa = errors.New("izmjena propisa ne postoji")

const potvrdaUpsert = `INSERT INTO propisi_potvrde (id, propis_id, izmjena_id, oznaka, sadrzaj, potvrdjeno, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET propis_id = excluded.propis_id, izmjena_id = excluded.izmjena_id, oznaka = excluded.oznaka,
		sadrzaj = excluded.sadrzaj, potvrdjeno = excluded.potvrdjeno, created_at = excluded.created_at`

// upisiPotvrdu stavlja potvrdu na površinu. Isti upis rade lokalno
// spremanje i primjena s drugog računala, pa u njemu nema sata.
func upisiPotvrdu(ctx context.Context, tx *sql.Tx, p *models.PotvrdaClanka) error {
	sadrzaj, _ := json.Marshal(p) // struktura bez mapa, kanala i funkcija: ne može pasti
	_, err := tx.ExecContext(ctx, potvrdaUpsert, p.ID, p.PropisID, p.IzmjenaID, p.Oznaka, string(sadrzaj),
		p.Potvrdjeno.UTC(), p.CreatedAt.UTC())
	return err
}

// SpremiPotvrdu upisuje potvrdu dijela nakon izmjene s verzijom u knjizi.
// Identitet i propis izvodi iz izmjene i oznake dijela, a vrijeme prve
// potvrde zadržava iz zapisa na površini. Otiske prijedloga koji je
// administrator gledao (propisi.CekaPotvrdu) predaje pozivatelj; bez njih ih
// repozitorij izračuna iz onoga što je sad na površini. Ponovna potvrda istog dijela je
// nova verzija istog zapisa; na dva računala vrijedi kasnija.
func (r *PropisiRepository) SpremiPotvrdu(ctx context.Context, p *models.PotvrdaClanka) error {
	return r.uTransakciji(ctx, func(tx *sql.Tx) error {
		iz, err := jedanZapis[models.IzmjenaPropisa](ctx, tx, `SELECT sadrzaj FROM propisi_izmjene WHERE id = ?`, p.IzmjenaID)
		if err != nil {
			return err
		}
		if iz == nil {
			return ErrNemaIzmjenePropisa
		}
		p.ID, p.PropisID, p.Uklonjeno = models.IDPotvrde(iz.ID, p.Oznaka), iz.PropisID, nil
		p.Dio.Oznaka = p.Oznaka
		prije, err := jedanZapis[models.PotvrdaClanka](ctx, tx, `SELECT sadrzaj FROM propisi_potvrde WHERE id = ?`, p.ID)
		if err != nil {
			return err
		}
		if prije != nil {
			p.CreatedAt = prije.CreatedAt
		}
		if p.OtisakIzmjene == "" || p.OtisakPrije == "" {
			if p.OtisakIzmjene, p.OtisakPrije, err = otisciPotvrde(ctx, tx, iz, p.Oznaka); err != nil {
				return err
			}
		}
		p.CreatedAt, p.Potvrdjeno = vremenaZapisa(p.CreatedAt)
		if err := staneURazmjenu(p); err != nil {
			return err
		}
		if err := upisiPotvrdu(ctx, tx, p); err != nil {
			return err
		}
		_, err = r.rec.Record(ctx, tx, EntityPropisiPotvrde, p.ID, p)
		return err
	})
}

// UkloniPotvrdu miče potvrdu s površine i bilježi spomenik s razlogom: dio
// se vraća na prijedlog programa i opet čeka potvrdu. Potvrda koje nema ne
// mijenja ništa.
func (r *PropisiRepository) UkloniPotvrdu(ctx context.Context, id string, u models.Uklanjanje) error {
	return r.uTransakciji(ctx, func(tx *sql.Tx) error {
		p, err := jedanZapis[models.PotvrdaClanka](ctx, tx, `SELECT sadrzaj FROM propisi_potvrde WHERE id = ?`, id)
		if err != nil || p == nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM propisi_potvrde WHERE id = ?`, id); err != nil {
			return err
		}
		p.Uklonjeno = &u
		_, err = r.rec.Archive(ctx, tx, EntityPropisiPotvrde, id, p)
		return err
	})
}

// spomeniciPotvrda bilježi uklanjanje potvrda koje se po vezi r oslanjaju
// na zapis id: onih na površini, s razlogom, i onih koje su samo u knjizi,
// s njihovom zadnjom verzijom. Površinu ne dira; potvrde odlaze s
// roditeljem kaskadom.
func (r *PropisiRepository) spomeniciPotvrda(ctx context.Context, tx *sql.Tx, veza vezaNaRoditelja, id string, u *models.Uklanjanje) error {
	potvrde, err := viseZapisa[models.PotvrdaClanka](ctx, tx, `SELECT sadrzaj FROM propisi_potvrde WHERE `+veza.stupac+` = ? ORDER BY id`, id)
	for i := range potvrde {
		if err == nil {
			potvrde[i].Uklonjeno = u
			_, err = r.rec.Archive(ctx, tx, EntityPropisiPotvrde, potvrde[i].ID, &potvrde[i])
		}
	}
	if err != nil {
		return err
	}
	return arhivirajSamoUKnjizi(ctx, tx, r.rec, veza, id)
}

// Potvrda čita potvrdu po oznaci zapisa; nil, nil kad je nema
func (r *PropisiRepository) Potvrda(ctx context.Context, id string) (*models.PotvrdaClanka, error) {
	return jedanZapis[models.PotvrdaClanka](ctx, r.db, `SELECT sadrzaj FROM propisi_potvrde WHERE id = ?`, id)
}

// PotvrdeClanaka su sve potvrde propisa, po izmjeni i oznaci dijela; red
// izmjena za slaganje stanja daje propisi.SloziStanje
func (r *PropisiRepository) PotvrdeClanaka(ctx context.Context, propisID string) ([]models.PotvrdaClanka, error) {
	return viseZapisa[models.PotvrdaClanka](ctx, r.db, `SELECT sadrzaj FROM propisi_potvrde WHERE propis_id = ?
		ORDER BY izmjena_id, oznaka`, propisID)
}

// otisciPotvrde su otisci za potvrdu dijela oznaka nakon izmjene iz, iz
// propisa, izmjena i potvrda na površini (propisi.OtisciPotvrde). Propis
// izmjene uvijek postoji (strani ključ).
func otisciPotvrde(ctx context.Context, tx *sql.Tx, iz *models.IzmjenaPropisa, oznaka string) (string, string, error) {
	p, err := jedanZapis[models.Propis](ctx, tx, `SELECT sadrzaj FROM propisi WHERE id = ?`, iz.PropisID)
	var izmjene []models.IzmjenaPropisa
	var potvrde []models.PotvrdaClanka
	if err == nil {
		izmjene, err = viseZapisa[models.IzmjenaPropisa](ctx, tx, `SELECT sadrzaj FROM propisi_izmjene WHERE propis_id = ?`, iz.PropisID)
	}
	if err == nil {
		potvrde, err = viseZapisa[models.PotvrdaClanka](ctx, tx, `SELECT sadrzaj FROM propisi_potvrde WHERE propis_id = ?`, iz.PropisID)
	}
	if err != nil || p == nil {
		return "", "", err
	}
	o1, o2, _ := propisi.OtisciPotvrde(*p, izmjene, potvrde, iz.ID, oznaka) // izmjena je među izmjenama: pročitana je u istoj transakciji
	return o1, o2, nil
}
