package repository

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
)

// Sažimanje knjige ne briše članstvo koje više nije zadnja verzija svog
// zapisa. Laptop je primio osnivač, a poslije je pod istim imenom stiglo
// članstvo drugog računala s drugim ključem. Razmjena ključ imena bira iz
// svih članstava u knjizi i vrijedi prvo izdano (peers, clanstvo_oznake.go);
// da sažimanje ostavi samo zadnju verziju, ime bi poslije pripalo drugom
// računalu. Isto članstvo upisano dvaput sažimanje i dalje svodi na jedno.
func TestSazimanjeCuvaSvaClanstva(t *testing.T) {
	ctx := context.Background()
	x := noviCvorZaRazmjenu(t, "ured-vukovar")
	clanstvo := func(cvor, kljuc, potpis string) ledger.Version {
		t.Helper()
		p, err := json.Marshal(map[string]any{"deviceId": "laptop-vinkovci", "deviceKey": kljuc, "issuedBy": cvor,
			"issuedAt": time.Now().UTC(), "signature": potpis})
		if err != nil {
			t.Fatal(err)
		}
		return ledger.Version{VersionID: uuid.Must(uuid.NewV7()).String(), Entity: "memberships", EntityID: "laptop-vinkovci",
			NodeID: cvor, Payload: p, CreatedAt: time.Now().UTC(), SchemaVersion: 1}
	}
	prvo := clanstvo("cop-osijek", "kljuc-laptopa", "potpis-osnivaca")
	ponovno := prvo
	ponovno.VersionID = uuid.Must(uuid.NewV7()).String()
	stigle := []ledger.Version{prvo, ponovno, clanstvo("ured-server", "kljuc-drugog", "potpis-primatelja")}
	// oba autora poslije upišu još nešto, pa članstva nisu zadnje što su
	// upisali (to sažimanje ionako čuva)
	for _, autor := range []string{"cop-osijek", "ured-server"} {
		v := clanstvo(autor, "kljuc-"+autor, "potpis-"+autor)
		v.EntityID = autor
		stigle = append(stigle, v)
	}
	if _, err := x.rec.Apply(ctx, stigle); err != nil {
		t.Fatal(err)
	}
	if _, err := x.db.Exec(`UPDATE record_versions SET created_at = ?`, time.Now().AddDate(0, 0, -200)); err != nil {
		t.Fatal(err)
	}
	rok := time.Now().AddDate(0, 0, -90)
	najava, err := ZaSazimanje(ctx, x.db, x.rec, rok)
	if err != nil {
		t.Fatal(err)
	}
	obrisano, err := SazmiKnjigu(ctx, x.db, x.rec, rok)
	if err != nil || obrisano != 1 || najava != 1 {
		t.Fatalf("sažimanje briše samo prvi upis istog članstva: obrisano %d, najavljeno %d, %v", obrisano, najava, err)
	}
	var potpisi []string
	rows, err := x.db.Query(`SELECT json_extract(payload, '$.signature') FROM record_versions WHERE entity_id = 'laptop-vinkovci' ORDER BY version_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		potpisi = append(potpisi, p)
	}
	if len(potpisi) != 2 || potpisi[0] != "potpis-osnivaca" || potpisi[1] != "potpis-primatelja" {
		t.Errorf("nakon sažimanja članstva laptopa: %v", potpisi)
	}
}

// Članstvo i ovlast čuvaju se po cijelom sadržaju: verzija s istim potpisom i
// drugim sadržajem ne zamjenjuje onu koja je bila prije
func TestSazimanjeClanstvoIstogPotpisa(t *testing.T) {
	x := noviCvor(t, "ured-vukovar")
	for _, entitet := range []string{"memberships", "ovlasti"} {
		var stigle []ledger.Version
		for i, izdano := range []string{"2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z", "2026-02-02T00:00:00Z"} {
			stigle = append(stigle, verzijaTrecega(t, i, entitet, "laptop-dalj", map[string]string{"deviceId": "laptop-dalj", "issuedAt": izdano, "signature": "isti"}))
		}
		stigle = append(stigle, verzijaTrecega(t, len(stigle), "probni", entitet, map[string]string{"id": entitet}))
		if _, err := x.rec.Apply(ctxRaz, stigle); err != nil {
			t.Fatal(err)
		}
		_, err := SazmiKnjigu(ctxRaz, x.db, x.rec, time.Now().Add(time.Hour))
		nuzno(t, err)
		var ostale []string
		povijest, err := x.rec.History(ctxRaz, entitet, "laptop-dalj")
		nuzno(t, err)
		for _, v := range povijest {
			ostale = append(ostale, v.VersionID)
		}
		if len(ostale) != 2 || ostale[0] != stigle[2].VersionID || ostale[1] != stigle[1].VersionID {
			t.Errorf("%s nakon sažimanja: %v", entitet, ostale)
		}
	}
}

// Zapis koji vrijedi po svojem potpisu ostaje i kad isti sadržaj poslije
// stigne u drugom obliku (kao niz znakova) ili u drugom kanalu: takva verzija
// ne vrijedi, ili ne ide svima
func TestSazimanjeCuvaPotpisanZapisUzPrijepis(t *testing.T) {
	for _, entitet := range []string{"memberships", "ovlasti", entitetOpozivi, EntityPotvrdePrava} {
		for ime, prijepis := range map[string]func(*ledger.Version){
			"niz znakova": func(v *ledger.Version) {
				b, err := json.Marshal(string(v.Payload))
				nuzno(t, err)
				v.Payload = b
			},
			"drugi kanal": func(v *ledger.Version) { v.Channel = "primjer/7/2026" },
		} {
			x := noviCvor(t, "ured-vukovar")
			var stigle []ledger.Version
			for i := range 3 {
				stigle = append(stigle, verzijaTrecega(t, i, entitet, "zapis-1", map[string]string{"id": "zapis-1", "potpis": "abc"}))
			}
			prijepis(&stigle[1])
			stigle[2].Payload = json.RawMessage(`{"id":"zapis-1"}`)
			for i, kanal := range []string{"", stigle[1].Channel} {
				z := verzijaTrecega(t, 3+i, "probni", entitet, map[string]string{"id": entitet})
				z.Channel = kanal
				stigle = append(stigle, z)
			}
			if n, err := x.rec.Apply(ctxRaz, stigle); err != nil || n != len(stigle) {
				t.Fatal(n, err)
			}
			_, err := SazmiKnjigu(ctxRaz, x.db, x.rec, time.Now().Add(time.Hour))
			nuzno(t, err)
			povijest, err := x.rec.History(ctxRaz, entitet, "zapis-1")
			nuzno(t, err)
			if !slices.ContainsFunc(povijest, func(v ledger.Version) bool { return v.VersionID == stigle[0].VersionID }) {
				t.Errorf("%s, %s: zapis je obrisan, ostalo %d verzija", entitet, ime, len(povijest))
			}
		}
	}
}
