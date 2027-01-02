package repository

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/models"
)

// verzijaNacrta je redak povijesti prijave iz knjige verzija za provjeru
// istodobnog uređivanja nacrta na više računala prije razmjene.
type verzijaNacrta struct {
	versionID  string
	nodeID     string
	supersedes string
	archived   bool
	payload    string
	createdAt  time.Time
}

// SukobNacrta provjerava je li nacrt prijave zadane oznake uređivan nezavisno
// na dva ili više računala prije razmjene, a da poslije zadnje verzije još
// nije ponovno spremljen ni objavljen. Vraća nil kad takvog sukoba nema.
func (r *PrijavaRepository) SukobNacrta(ctx context.Context, id string) (*models.SukobNacrtaPrijave, error) {
	verzije, err := r.verzijePrijave(ctx, id)
	if err != nil || len(verzije) < 2 {
		return nil, err
	}
	return sukobIzVerzijaNacrta(id, verzije), nil
}

// verzijePrijave čita verzije jedne prijave redom nastanka po indeksu idx_versions_entity.
func (r *PrijavaRepository) verzijePrijave(ctx context.Context, id string) ([]verzijaNacrta, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT version_id, node_id, supersedes, archived, payload, created_at
		FROM record_versions
		WHERE entity = ? AND entity_id = ? AND `+ledger.UvjetVremena("created_at")+`
		ORDER BY version_id ASC
	`, EntityPrijave, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []verzijaNacrta
	for rows.Next() {
		var v verzijaNacrta
		if err := rows.Scan(&v.versionID, &v.nodeID, &v.supersedes, &v.archived, &v.payload, &v.createdAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// sukobIzVerzijaNacrta traži aktivne paralelne grane istog nacrta kad je
// zadnja verzija još živ nacrt i nijedna verzija u povijesti nije objavljena.
func sukobIzVerzijaNacrta(id string, verzije []verzijaNacrta) *models.SukobNacrtaPrijave {
	zadnja, ok := inacicaNacrtaIzSadrzaja(id, verzije[len(verzije)-1])
	if !ok || imaObjavljenuVerziju(id, verzije) {
		return nil
	}
	ranije := ranijeInaciceNacrta(id, verzije, zamijenjeneVerzije(verzije))
	if len(ranije) == 0 {
		return nil
	}
	return &models.SukobNacrtaPrijave{PrijavaID: id, Inacice: append(ranije, zadnja)}
}

// imaObjavljenuVerziju javlja postoji li u povijesti živa objavljena verzija
// prijave, u kojem slučaju zapis na površini više nije nacrt.
func imaObjavljenuVerziju(id string, verzije []verzijaNacrta) bool {
	for _, v := range verzije {
		if v.archived {
			continue
		}
		var p models.PrijavaSTerena
		if json.Unmarshal([]byte(v.payload), &p) == nil && p.ID == id && p.Objavljena() {
			return true
		}
	}
	return false
}

// zamijenjeneVerzije vraća skup oznaka verzija na koje se nastavlja barem
// jedna druga verzija u povijesti.
func zamijenjeneVerzije(verzije []verzijaNacrta) map[string]bool {
	out := make(map[string]bool, len(verzije))
	for _, v := range verzije {
		if v.supersedes != "" {
			out[v.supersedes] = true
		}
	}
	return out
}

// ranijeInaciceNacrta skuplja najnoviju nezamijenjenu inačicu svakog drugog
// računala koju zadnja verzija nije mogla vidjeti, redom nastanka.
func ranijeInaciceNacrta(id string, verzije []verzijaNacrta, zamijenjene map[string]bool) []models.InacicaNacrtaPrijave {
	zadnja := verzije[len(verzije)-1]
	vidjeni := map[string]bool{zadnja.nodeID: true}
	var obrnuto []models.InacicaNacrtaPrijave
	for i := len(verzije) - 2; i >= 0; i-- {
		v := verzije[i]
		if !jeRanijaGrana(v, zadnja, zamijenjene, vidjeni) {
			continue
		}
		if u, ok := inacicaNacrtaIzSadrzaja(id, v); ok {
			vidjeni[v.nodeID] = true
			obrnuto = append(obrnuto, u)
		}
	}
	slices.Reverse(obrnuto)
	return obrnuto
}

// jeRanijaGrana javlja je li verzija v nezamijenjena grana drugog računala
// koju zadnja verzija pri spremanju nije imala kao prethodnicu.
func jeRanijaGrana(v, zadnja verzijaNacrta, zamijenjene, vidjeni map[string]bool) bool {
	return v.nodeID != "" && !vidjeni[v.nodeID] && !zamijenjene[v.versionID] && zadnja.supersedes < v.versionID
}

// inacicaNacrtaIzSadrzaja čita živu verziju nacrta iz JSON-a i odbacuje
// obrisane, objavljene ili verzije druge prijave.
func inacicaNacrtaIzSadrzaja(id string, v verzijaNacrta) (models.InacicaNacrtaPrijave, bool) {
	if v.archived || v.nodeID == "" {
		return models.InacicaNacrtaPrijave{}, false
	}
	var p models.PrijavaSTerena
	if json.Unmarshal([]byte(v.payload), &p) != nil || p.ID != id || p.Objavljena() {
		return models.InacicaNacrtaPrijave{}, false
	}
	return models.InacicaNacrtaPrijave{
		NodeID:    v.nodeID,
		Naslov:    p.Naslov,
		Opis:      p.Opis,
		Slike:     naziviSlikaNacrta(p.Slike),
		CreatedAt: v.createdAt,
	}, true
}

// naziviSlikaNacrta vraća nazive fotografija u inačici nacrta; fotografija bez
// naziva dobiva opis „bez imena”.
func naziviSlikaNacrta(slike []models.SlikaPrijave) []string {
	if len(slike) == 0 {
		return nil
	}
	out := make([]string, len(slike))
	for i, sl := range slike {
		naziv := strings.TrimSpace(sl.Naziv)
		if naziv == "" {
			naziv = "bez imena"
		}
		out[i] = naziv
	}
	return out
}
