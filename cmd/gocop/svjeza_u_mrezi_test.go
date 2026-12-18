package main

import (
	"context"
	"encoding/json"
	"testing"

	"gocop/internal/ledger"
)

// Svježa arhiva pita kazalo mreže ima li letva paket, i kad ovdje nije
// ugrađen; povučen paket se ne broji. Bez razmjene se ne pita.
func TestSvjezaArhivaPitaKazaloMreze(t *testing.T) {
	ctx := context.Background()
	baza, rec, _ := cvorZaTest(t, "laptop")
	ra := &razmjenaArhive{baza: baza, rec: rec, javljeno: map[string]bool{}}
	p, err := json.Marshal(paketUKnjizi{Letva: "u-mrezi", Izdanje: 1, Otisak: "o", Sadrzaj: "s", Izdao: "ured"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rec.Apply(ctx, []ledger.Version{
		{VersionID: "00000001-0000-7000-8000-000000000001", Entity: EntitetArhive, EntityID: "u-mrezi",
			NodeID: "ured", Payload: p, SchemaVersion: ledger.SchemaVersion},
		{VersionID: "00000001-0000-7000-8000-000000000002", Entity: EntitetArhive, EntityID: "povucen",
			NodeID: "ured", Payload: p, SchemaVersion: ledger.SchemaVersion, Archived: true},
	}); err != nil {
		t.Fatal(err)
	}
	if s := novaSvjezaArhiva(baza, nil, "", nil, nil, nil); s.ulagac.UMrezi != nil {
		t.Error("bez razmjene svježa arhiva pita mrežu")
	}
	u := novaSvjezaArhiva(baza, nil, "", nil, nil, ra).ulagac
	for letva, zeli := range map[string]bool{"u-mrezi": true, "povucen": false, "nepoznata": false} {
		if ima, err := u.UMrezi(letva); err != nil || ima != zeli {
			t.Errorf("%s: u mreži %v (%v), želim %v", letva, ima, err, zeli)
		}
	}
	baza.Close()
	if _, err := u.UMrezi("u-mrezi"); err == nil {
		t.Error("kazalo koje se ne da pročitati nije javilo grešku")
	}
}
