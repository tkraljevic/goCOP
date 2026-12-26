package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"gocop/internal/models"
)

// List predan dok se prijava objavljuje: prijava je objavljena, a razlog kaže da je list predan
func TestObjavaPrijaveUzPredanList(t *testing.T) {
	o := novaOkolinaPrijava(t)
	sad := time.Now()
	p := o.nacrt(t, sad, sad)
	objavljena, bezLista, err := o.prijave.Objavi(context.Background(), o.pero, p.ID, nil, func(p *models.PrijavaSTerena) ([]byte, error) {
		_, err := o.baza.Exec(`UPDATE vodocuvarski_listovi SET predano_at = ? WHERE id = ?`, sad.UTC(), p.ListID)
		return []byte("%PDF-1.4\n%%EOF\n"), err
	})
	if err != nil || objavljena.Status != models.PrijavaObjavljena || bezLista != ListPrijavePredan {
		t.Errorf("%+v %q %v", objavljena, bezLista, err)
	}
	if got := bezUpisaNaList(errors.New("disk je pun")); got != ListPrijaveNijeSpremljen {
		t.Error(got)
	}
}
