package repository

import (
	"context"
	"database/sql"
	"strings"

	"gocop/internal/db"
	"gocop/internal/models"
)

// prenesiNazivNasipaUDionice u istoj transakciji prenosi novi naziv objekta
// na dionice koje taj objekt drže kao nasip i bilježi verziju svake
// promijenjene dionice.
func (r *StructureRepository) prenesiNazivNasipaUDionice(ctx context.Context, tx *sql.Tx, id, stariNaziv, noviNaziv string) error {
	if strings.TrimSpace(noviNaziv) == "" || stariNaziv == noviNaziv {
		return nil
	}
	codes, err := idsOf(ctx, tx, `
		SELECT DISTINCT section_code FROM section_structures
		WHERE structure_id = ?
		ORDER BY section_code ASC
	`, id)
	if err != nil {
		return err
	}
	for _, code := range codes {
		if err := r.prenesiNazivNasipaUDionicu(ctx, tx, code, id, stariNaziv, noviNaziv); err != nil {
			return err
		}
	}
	return nil
}

// prenesiNazivNasipaUDionicu mijenja naziv preimenovanog nasipa u jednoj
// dionici i zapisuje njezinu novu verziju ako je išta promijenjeno.
func (r *StructureRepository) prenesiNazivNasipaUDionicu(ctx context.Context, tx *sql.Tx, code, id, stariNaziv, noviNaziv string) error {
	sec, err := getSectionTx(ctx, tx, code)
	if err := smijeSePrepisati(sec.Necitljivo, err, "dionice"); err != nil {
		return err
	}
	if !promijeniNazivNasipaUDionici(&sec, id, stariNaziv, noviNaziv) {
		return nil
	}
	sec.UpdatedAt = ""
	if err := db.WriteSection(ctx, tx, &sec); err != nil {
		return err
	}
	_, err = r.rec.Record(ctx, tx, EntitySections, sec.Code, sec)
	return err
}

// promijeniNazivNasipaUDionici ažurira naziv nasipa te pripadnih objekata i
// naselja samo u poddionicama koje doista drže zadani objekt kao nasip.
func promijeniNazivNasipaUDionici(sec *models.Section, id, stariNaziv, noviNaziv string) bool {
	var promijenjeno bool
	for i := range sec.Parts {
		if promijeniNazivNasipaUPoddionici(&sec.Parts[i], id, stariNaziv, noviNaziv) {
			promijenjeno = true
		}
	}
	return promijenjeno
}

// promijeniNazivNasipaUPoddionici u jednoj poddionici zamjenjuje naziv
// zadanog nasipa te sve veze objekata i naselja koje su nosile njegov stari
// naziv, osim naziva koje u istoj poddionici i dalje nosi drugi nasip.
func promijeniNazivNasipaUPoddionici(p *models.SectionPart, id, stariNaziv, noviNaziv string) bool {
	kljucevi, promijenjeno := zamijeniNasipePoddionice(p.Embankments, id, stariNaziv, noviNaziv)
	if len(kljucevi) == 0 {
		return promijenjeno
	}
	for i := range p.Objects {
		if zamijeniNazivNaNasipu(&p.Objects[i].OnEmbankment, kljucevi, noviNaziv) {
			promijenjeno = true
		}
	}
	for i := range p.Territories {
		if zamijeniNazivNaNasipu(&p.Territories[i].OnEmbankment, kljucevi, noviNaziv) {
			promijenjeno = true
		}
	}
	return promijenjeno
}

// zamijeniNasipePoddionice mijenja naziv svakog nasipa s identifikatorom id i
// vraća skup starih usporednih ključeva koje smije preuzeti novi naziv.
func zamijeniNasipePoddionice(nasipi []models.PartEmbankment, id, stariNaziv, noviNaziv string) (map[string]bool, bool) {
	var ima, promijenjeno bool
	kljucevi, ostali := map[string]bool{}, map[string]bool{}
	for i := range nasipi {
		k := kljucNazivaNasipa(nasipi[i].Name)
		if nasipi[i].StructureID != id {
			ostali[k] = true
			continue
		}
		ima = true
		kljucevi[k] = true
		if nasipi[i].Name != noviNaziv {
			nasipi[i].Name = noviNaziv
			promijenjeno = true
		}
	}
	if !ima {
		return nil, false
	}
	kljucevi[kljucNazivaNasipa(stariNaziv)] = true
	delete(kljucevi, "")
	for k := range ostali {
		delete(kljucevi, k)
	}
	return kljucevi, promijenjeno
}

// zamijeniNazivNaNasipu mijenja naziv nasipa u jednom polju ako njegov stari
// ključ pripada preimenovanom nasipu.
func zamijeniNazivNaNasipu(polje *string, kljucevi map[string]bool, noviNaziv string) bool {
	if !kljucevi[kljucNazivaNasipa(*polje)] || *polje == noviNaziv {
		return false
	}
	*polje = noviNaziv
	return true
}

// kljucNazivaNasipa svodi naziv nasipa na usporedni ključ: mala slova, crtice
// u razmak i sažeti razmaci — isto pravilo kao na kartici dionice.
func kljucNazivaNasipa(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.NewReplacer("-", " ", "–", " ").Replace(s))), " ")
}
