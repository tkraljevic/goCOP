package ledger

import (
	"context"
	"testing"
	"time"
)

// Zadani zapis nosi ispravnu oznaku iz davnine: druga računala ga prime, a
// svaka izmjena i svako brisanje, i ono upisano ranije na drugom računalu,
// u poretku je iza njega. Vrijeme nastanka ostaje današnje.
func TestZadanoJeIspredSvakeIzmjene(t *testing.T) {
	ctx := context.Background()
	mreza, novo := New(openTestDB(t), "ured"), New(openTestDB(t), "laptop")
	izmjena, err := mreza.Record(ctx, mreza.db, "mts_vrste", "lopata", probni{"Lopata, velika", 1})
	if err != nil {
		t.Fatal(err)
	}
	brisanje, err := mreza.Archive(ctx, mreza.db, "mts_vrste", "kramp", probni{"Kramp", 1})
	if err != nil {
		t.Fatal(err)
	}
	for id, tudja := range map[string]string{"lopata": izmjena, "kramp": brisanje} {
		upisan, err := novo.RecordZadano(ctx, novo.db, "mts_vrste", id, probni{"Zadano", 0})
		if err != nil || !upisan {
			t.Fatalf("%s: upisan %v, %v", id, upisan, err)
		}
		v, err := novo.Latest(ctx, "mts_vrste", id)
		if err != nil {
			t.Fatal(err)
		}
		if v.VersionID >= tudja || v.Archived || v.Supersedes != "" || v.NodeID != "laptop" || v.Channel != "" {
			t.Errorf("zadana verzija uz %s: %+v", tudja, v)
		}
		if err := ProvjeriPrimljenu(*v, "ured", time.Now()); err != nil {
			t.Errorf("drugo računalo ne bi primilo zadanu verziju: %v", err)
		}
		if od := time.Since(v.CreatedAt); od < 0 || od > time.Minute {
			t.Errorf("vrijeme nastanka: %v", v.CreatedAt)
		}
	}
}

// Zapis koji knjiga već ima ne upisuje se kao zadani, ni kad je obrisan
func TestZadanoNeDiraPostojeciZapis(t *testing.T) {
	ctx := context.Background()
	r := New(openTestDB(t), "ured")
	if _, err := r.Record(ctx, r.db, "blagdani", "bozic", probni{"Božić", 25}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Archive(ctx, r.db, "blagdani", "praznik", probni{"Praznik", 1}); err != nil {
		t.Fatal(err)
	}
	if upisan, err := r.RecordZadano(ctx, r.db, "blagdani", "uskrs", probni{"Uskrs", 0}); err != nil || !upisan {
		t.Fatalf("prvi upis: %v %v", upisan, err)
	}
	for _, id := range []string{"bozic", "praznik", "uskrs"} {
		if upisan, err := r.RecordZadano(ctx, r.db, "blagdani", id, probni{"Zadano", 0}); err != nil || upisan {
			t.Errorf("%s: upisan %v, %v", id, upisan, err)
		}
		if h, err := r.History(ctx, "blagdani", id); err != nil || len(h) != 1 {
			t.Errorf("%s ima %d verzija, %v", id, len(h), err)
		}
	}
	if upisan, err := r.RecordZadano(ctx, r.db, "blagdani", "", probni{}); err == nil || upisan {
		t.Error("zadani zapis bez oznake je upisan")
	}
	r.db.Close()
	if upisan, err := r.RecordZadano(ctx, r.db, "blagdani", "novi", probni{}); err == nil || upisan {
		t.Error("upis bez baze prošao je bez greške")
	}
}

// Kasniji upis dobije manju oznaku, a nijedna ne stoji iza krajZadanih, ni
// kad sat računala pokazuje krivu godinu
func TestVrijemeZadanog(t *testing.T) {
	dan := func(g int) time.Time { return time.Date(g, 12, 23, 8, 0, 0, 0, time.UTC) }
	if a, b := vrijemeZadanog(dan(2026)), vrijemeZadanog(dan(2026).Add(time.Millisecond)); !b.Before(a) {
		t.Errorf("kasniji upis nema manje vrijeme: %v, %v", a, b)
	}
	for _, g := range []int{1970, 2001, 2010, 2026, 2060, 2200} {
		id := oznakaZa(vrijemeZadanog(dan(g)))
		kad, ok := VrijemeOznake(id)
		if !ok || kad.After(krajZadanih) {
			t.Errorf("sat na %d.: oznaka %s, vrijeme %v", g, id, kad)
		}
		if _, err := oznakaVerzije(id); err != nil {
			t.Errorf("sat na %d.: %v", g, err)
		}
	}
}
