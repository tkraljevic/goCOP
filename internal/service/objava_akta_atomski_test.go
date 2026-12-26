package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Kad se napomena nadzora iz akta ne uspije upisati, u dnevniku i knjizi
// verzija ne smije ostati prazan novi list (ni kad za taj dan nema lista,
// ni kad je zatečeni list u međuvremenu potvrđen).
func TestNapomenaIzAktaNeOstavljaPrazanList(t *testing.T) {
	t.Run("nema lista za dan", func(t *testing.T) {
		p := novaUpisiProba(t)
		ctx := context.Background()
		dan := time.Date(2026, time.October, 8, 0, 0, 0, 0, models.Zagreb)
		akt := &models.Akt{OvjerioID: uuid.NewString(), Ovjerio: "Nina Nadzorić", Dionice: []models.AktDionica{{Code: "P.1.1"}}}
		var verzijaPrije int
		if err := p.baza.QueryRow(`SELECT COUNT(*) FROM record_versions`).Scan(&verzijaPrije); err != nil {
			t.Fatal(err)
		}
		if _, err := p.baza.Exec(`CREATE TRIGGER odbij_upis BEFORE INSERT ON journal_entries BEGIN SELECT RAISE(ABORT, 'kvar'); END`); err != nil {
			t.Fatal(err)
		}
		if err := p.s.NapomenaNadzoraIzAkta(ctx, p.uslugaB, dan, akt, "redovna obrana"); err == nil {
			t.Fatal("očekivana greška upisa napomene")
		}
		listovi, err := p.repo.ListSheets(ctx, p.uslugaB.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(listovi) != 0 {
			t.Fatalf("ostalo je %d praznih listova nakon neuspjele napomene", len(listovi))
		}
		var verzijaPoslije int
		if err := p.baza.QueryRow(`SELECT COUNT(*) FROM record_versions`).Scan(&verzijaPoslije); err != nil {
			t.Fatal(err)
		}
		if verzijaPoslije != verzijaPrije {
			t.Errorf("knjiga verzija: prije %d, poslije %d (ostala verzija praznog lista)", verzijaPrije, verzijaPoslije)
		}
	})

	t.Run("zatečeni list potvrđen u međuvremenu", func(t *testing.T) {
		p := novaUpisiProba(t)
		ctx := context.Background()
		list, _ := p.nalog(t, p.uslugaB, p.oUB)
		dan := pocetakDana(list.Date.In(models.Zagreb))
		akt := &models.Akt{OvjerioID: uuid.NewString(), Ovjerio: "Nina Nadzorić"}

		if _, err := p.baza.Exec(`CREATE TRIGGER odbij_napomenu BEFORE INSERT ON journal_entries WHEN NEW.kind = 'NAPOMENA' BEGIN SELECT RAISE(ABORT, 'kvar'); END`); err != nil {
			t.Fatal(err)
		}
		gotovo := p.potvrdiDrugomVezom(t, list.ID)
		err := p.s.NapomenaNadzoraIzAkta(ctx, p.uslugaB, dan, akt, "redovna obrana")
		if cerr := <-gotovo; cerr != nil {
			t.Fatal(cerr)
		}
		if err == nil {
			t.Fatal("očekivana greška upisa napomene na zamjenski list")
		}
		listovi, err := p.repo.ListSheets(ctx, p.uslugaB.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(listovi) != 1 {
			t.Fatalf("listova %d, želim samo zatečeni potvrđeni list (bez praznog novog)", len(listovi))
		}
	})
}
