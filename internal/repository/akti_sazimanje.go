package repository

import (
	"context"
	"time"

	"gocop/internal/ledger"
)

// pravilaSazimanja čuvaju pri sažimanju knjige i verzije koje nisu zadnje, a
// površina ih treba. Akt zadržava zadnju verziju svake svoje ovjere: na
// površini stoji najnovija ovjerena verzija i kad je poslije nje stigao
// nacrt s drugog čvora (aktNaPovrsini), a druga ovjera istog nacrta stoji
// samo u knjizi (drugeOvjereAkata). Bez toga bi obnova površine pri
// pokretanju vratila ovjeren akt u nacrt, a sukob oznake nestao bez odluke
// (Odluke (8. 10. 2026.), pitanje 4). Akt zadržava i zadnju verziju svakog
// poništenja i svakog popisa zamjena skena: površina ih uzima iz cijele
// povijesti ovjere (sPonistenjemIZamjenama), pa bi bez toga obnova površine
// vratila poništen akt ili izgubila zamjenu skena s drugog računala.
//
// Dnevnik zadržava zadnju verziju svake ovjere, a upis, list i dežurstvo
// zadnju živu verziju: na površini ovjerenog dnevnika stoji najnovija
// ovjerena verzija i ono što brisanje s čvora bez ovjere nije odnijelo
// (dnevnikNaPovrsini, zivoDijeteOvjerenog). Bez toga bi obnova površine
// nakon sažimanja skinula ovjeru ili obrisala zapise ovjerenog dnevnika
// (Odluke (30. 10. 2026.)).
//
// Članstvo ostaje svako, po cijelom sadržaju: razmjena ključ računala bira iz svih
// članstava u knjizi, a vrijedi prvo izdano (peers, clanstvo_oznake.go).
// Kad bi ostala samo zadnja verzija, tuđe članstvo pod istim imenom, koje
// je stiglo poslije, nakon sažimanja zauzelo bi to ime. Isto vrijedi za
// ovlasti za primanje: opoziv člana čita ih iz svih verzija u knjizi. Po
// samom potpisu ne ide: verzija s istim potpisom i drugim sadržajem ne
// vrijedi, a zamijenila bi onu koja vrijedi.
//
// Opoziv ostaje svaki, po cijelom sadržaju: provjera opoziva čita i knjigu
// (peers.opozvano), pa u knjizi ostaje svaka verzija opoziva koja se
// sadržajem razlikuje od drugih.
//
// Izdavatelj potpisa ostaje svaki (po certifikatu): računalo s novim
// ključem izda novog pod istim imenom, a provjera potpisa čita i stare iz
// knjige (IzdavateljiIzKnjige).
//
// Potvrda prava ostaje svaka, po cijelom sadržaju: što vrijedi, računa se iz svih
// verzija zapisa (valjaneOdluke). Kad bi ostala samo zadnja, potvrdu bi mogla
// zamijeniti kasnija verzija pod istom oznakom koja ne vrijedi.
//
// Računi i dužnosti ne sažimaju se uopće, ni na jednom računalu: po cijeloj
// njihovoj povijesti odlučuje se koja prava vrijede. Ista izmjena može početi
// čekati odluku tek kad osoba poslije dobije upravu, pa se unaprijed ne zna
// koja će ranija verzija trebati. Povijest im je mala.
var pravilaSazimanja = []ledger.ZadrziPo{
	{Entity: EntityUsers},
	{Entity: EntityDuties},
	{Entity: EntityAkti, Kljuc: "$.ovjera_kod"},
	{Entity: EntityAkti, Kljuc: "$.storno"},
	{Entity: EntityAkti, Kljuc: "$.zamjene_skena"},
	{Entity: EntityJournals, Kljuc: "$.zakljuceno_at"},
	{Entity: EntityJournalEntries, Kljuc: "$.journal_id"},
	{Entity: EntityJournalSheets, Kljuc: "$.journal_id"},
	{Entity: EntityDezurstva, Kljuc: "$.journal_id"},
	{Entity: "memberships", Kljuc: "$"},
	{Entity: "ovlasti", Kljuc: "$"},
	{Entity: entitetOpozivi, Kljuc: "$"},
	{Entity: EntityPotpisniIzdavatelji, Kljuc: "$.cert"},
	{Entity: EntityPotvrdePrava, Kljuc: "$"},
	// stari tekst ostaje u povijesti (plan Propisa): svaka verzija s
	// drugačijim tekstom dijelova
	{Entity: EntityPropisi, Kljuc: "$.otisak"},
	{Entity: EntityPropisiIzmjene, Kljuc: "$.otisak"},
}

// ZaSazimanje broji verzije koje bi SazmiKnjigu obrisala, za pregled prije
// radnje
func ZaSazimanje(ctx context.Context, rec *ledger.Recorder, rok time.Time) (int, error) {
	return rec.Compactable(ctx, rok, pravilaSazimanja...)
}
