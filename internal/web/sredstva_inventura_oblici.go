package web

import (
	"math"
	"strings"

	"gocop/internal/models"
)

// Vodi li se vrsta prazno i napunjeno može se u katalogu promijeniti između
// dvije inventure, ili dok je obrazac inventure otvoren. Ono što je
// prebrojano po starom tada treba pokazati u recima kakvi su sada.

// obliciInventure su oblici za koje obrazac inventure može imati polja, po
// starom ili po novom
var obliciInventure = []string{models.OblikOsnovni, models.OblikPrazno, models.OblikPunjeno, models.OblikNeispravno}

// vodeSeUStavkama kaže kako se vode vrste u stavkama inventure: svaka ima
// oblike u kojima joj inventura ima retke
func vodeSeUStavkama(stavke []models.PopisnaStavka) map[string]models.VrstaSredstva {
	out := map[string]models.VrstaSredstva{}
	for _, st := range stavke {
		v := out[st.VrstaID]
		if st.Oblik != models.OblikOsnovni {
			v.Oblici = append(v.Oblici, st.Oblik)
		}
		out[st.VrstaID] = v
	}
	return out
}

// prebrojanoPrije je prebrojano na prošloj inventuri po recima inventure p
// (ključ "vrsta|oblik"); prazno kad prošle nema
func prebrojanoPrije(p, prosla *models.Popis) map[string]float64 {
	out := map[string]float64{}
	if prosla == nil {
		return out
	}
	vode := vodeSeUStavkama(p.Stavke)
	for _, st := range prosla.Stavke {
		out[st.VrstaID+"|"+vode[st.VrstaID].VodiKao(st.Oblik)] += st.Utvrdjeno
	}
	return out
}

// uRetkeInventure prenosi upisano u polja kakva obrazac ima sada: prebrojano
// bez oblika u polje za prazno, a prazno i napunjeno u jedno polje, zbrojeno.
// Bez toga bi polje ostalo prazno, a zaključenje bi zalihu knjižilo kao nulu.
func (u *upisaniBrojevi) uRetkeInventure(stavke []models.PopisnaStavka) {
	for vrsta, v := range vodeSeUStavkama(stavke) {
		for _, o := range obliciInventure {
			staro, novo := vrsta+":"+o, vrsta+":"+v.VodiKao(o)
			if staro != novo {
				u.prenesi("u:"+staro, "u:"+novo, zbrojiUpisano)
				u.prenesi("n:"+staro, "n:"+novo, spojiNapomene)
			}
		}
	}
}

// oznakaDodano stoji uz redak inventure kojeg prije nije bilo
const oznakaDodano = "redak je dodan, prebroji ga"

// oznakaRetka kaže zašto redak nacrta treba prebrojati: program ga je dodao pri
// otvaranju, ili mu se od spremanja promijenilo knjižno stanje. Prazna je kad
// je redak u redu.
func oznakaRetka(st models.PopisnaStavka) string {
	switch {
	case st.Dodano:
		return oznakaDodano
	case st.KnjiznoPrije != nil:
		return "knjižno je bilo " + kolicinaHR(*st.KnjiznoPrije) + ", prebroji ponovno"
	}
	return ""
}

// oznakeRedaka su oznake uz retke nacrta koje treba prebrojati (ključ
// "vrsta:oblik")
func oznakeRedaka(stavke []models.PopisnaStavka) map[string]string {
	out := map[string]string{}
	for _, st := range stavke {
		if oznaka := oznakaRetka(st); oznaka != "" {
			out[st.VrstaID+":"+st.Oblik] = oznaka
		}
	}
	return out
}

// napomenaStavke je napomena uz redak inventure u Excelu; uz redak koji treba
// prebrojati prvo piše to
func napomenaStavke(st models.PopisnaStavka) string {
	oznaka := oznakaRetka(st)
	if oznaka == "" || st.Napomena == "" {
		return oznaka + st.Napomena
	}
	return oznaka + "; " + st.Napomena
}

// dopuniRetke u vraćenom obrascu inventure nalazi retke kojih u poslanom nije
// bilo, a po knjizi na dan inventure imaju robu, npr. zato što je neispravna
// roba u međuvremenu stigla. Upisuje im količinu po knjizi, jer bi se prazno
// polje pročitalo kao nula i zaključenje bi tu robu izbrisalo. Vraća oznake uz
// retke (ključ "vrsta:oblik") i rečenicu za poruku, praznu kad ničega nema.
func (u *upisaniBrojevi) dopuniRetke(stavke []models.PopisnaStavka, stanje []models.StanjeVrste) (oznake map[string]string, recenica string) {
	var imena []string
	oznake, zajedno := map[string]string{}, map[string]float64{}
	vode, knjizno := vodeSeUStavkama(stavke), knjiznoPoPoljima(stanje)
	for i := range stavke {
		st := &stavke[i]
		kljuc := st.VrstaID + ":" + st.Oblik
		k := knjizno[kljuc]
		if math.Abs(k) <= 1e-9 || u.bioUObrascu(vode[st.VrstaID], st) {
			continue
		}
		st.Knjizno, oznake[kljuc] = k, oznakaDodano
		if k > 0 {
			u.Upisano["u:"+kljuc] = kolicinaPlain(k)
		}
		if u.r.Form.Has("u:" + st.VrstaID + ":") {
			zajedno[st.VrstaID] += max(k, 0)
		}
		imena = append(imena, redakVrste(models.VrstaSredstva{Naziv: st.VrstaNaziv}, st.Oblik))
	}
	for vrsta, dodano := range zajedno {
		if dodano > 0 {
			oznake[vrsta+":"+models.OblikPrazno] = u.odbijDodano("u:"+vrsta+":"+models.OblikPrazno, dodano)
		}
	}
	if len(imena) == 0 {
		return oznake, ""
	}
	return oznake, " U obrazac je u međuvremenu dodano, s količinom po knjizi: " + strings.Join(imena, ", ") + ". Prebroji i to."
}

// promijenjenoKnjizno u vraćenom obrascu inventure nalazi retke kojima se
// knjižno stanje promijenilo otkad je obrazac otvoren. Vraćeni obrazac nosi novo
// stanje, pa bi se bez oznake prebrojano usporedilo s njim, a nitko ne bi
// primijetio. Retke koje je označio dopuniRetke preskače. Vraća rečenicu za
// poruku, praznu kad promjene nema.
func (u *upisaniBrojevi) promijenjenoKnjizno(stavke []models.PopisnaStavka, oznake map[string]string) string {
	var promjene []string
	pokazano := u.pokazanoKnjizno(stavke)
	for i := range stavke {
		st := &stavke[i]
		kljuc := st.VrstaID + ":" + st.Oblik
		prije, bilo := pokazano[kljuc]
		if !bilo || oznake[kljuc] != "" || math.Abs(st.Knjizno-prije) <= 1e-9 {
			continue
		}
		st.KnjiznoPrije = &prije
		promjene = append(promjene, redakVrste(models.VrstaSredstva{Naziv: st.VrstaNaziv}, st.Oblik)+
			" bilo "+kolicinaHR(prije)+", sada "+kolicinaHR(st.Knjizno)+" "+st.Jedinica)
	}
	if len(promjene) == 0 {
		return ""
	}
	return " Knjižno stanje se u međuvremenu promijenilo: " + strings.Join(promjene, "; ") + ". Prebroji te retke ponovno."
}

// pokazanoKnjizno je knjižno stanje koje je poslani obrazac pokazao (skrivena
// polja "k:"), po recima kakvi su sada (ključ "vrsta:oblik")
func (u *upisaniBrojevi) pokazanoKnjizno(stavke []models.PopisnaStavka) map[string]float64 {
	out := map[string]float64{}
	for vrsta, v := range vodeSeUStavkama(stavke) {
		for _, o := range obliciInventure {
			if polje := "k:" + vrsta + ":" + o; u.r.Form.Has(polje) {
				k, _ := parseBroj(u.r.Form.Get(polje)) // polje je upisao program
				out[vrsta+":"+v.VodiKao(o)] += k
			}
		}
	}
	return out
}

// odbijDodano od količine prebrojane dok se vrsta vodila zajedno odbija ono što
// je upisano u dodane retke, jer bi se inače ista roba brojala dvaput. Vraća
// oznaku uz redak za prazno. Broj koji nije ispravan ostaje kako je upisan.
func (u *upisaniBrojevi) odbijDodano(polje string, dodano float64) string {
	if u.Neispravno[polje] {
		return "prije brojano zajedno s dodanim recima, upiši samo prazno"
	}
	zajedno, _ := parseBroj(u.Upisano[polje]) // prazno polje je nula
	u.Upisano[polje] = kolicinaHR(max(zajedno-dodano, 0))
	if dodano > zajedno+1e-9 {
		return "prije prebrojano zajedno " + kolicinaHR(zajedno) + ", a u dodanim recima po knjizi ima " + kolicinaHR(dodano) + "; provjeri oba broja"
	}
	return "prije prebrojano zajedno " + kolicinaHR(zajedno) + ", odbijeno " + kolicinaHR(dodano) + " iz dodanih redaka; provjeri"
}

// knjiznoPoPoljima je stanje po knjizi s ključem polja obrasca, "vrsta:oblik"
func knjiznoPoPoljima(stanje []models.StanjeVrste) map[string]float64 {
	out := map[string]float64{}
	for _, sv := range stanje {
		for o, k := range sv.PoOblicima {
			out[sv.Vrsta.ID+":"+o] = k
		}
	}
	return out
}

// bioUObrascu kaže je li poslani obrazac imao polje iz kojeg se redak puni, po
// starom ili po novom načinu vođenja vrste
func (u *upisaniBrojevi) bioUObrascu(v models.VrstaSredstva, st *models.PopisnaStavka) bool {
	for _, o := range obliciInventure {
		if v.VodiKao(o) == st.Oblik && u.r.Form.Has("u:"+st.VrstaID+":"+o) {
			return true
		}
	}
	return false
}

// prenesi seli upisano iz jednog polja u drugo, s oznakom da je neispravno.
// Kad je u drugome već nešto upisano, spoji kaže što piše u njemu.
func (u *upisaniBrojevi) prenesi(iz, uPolje string, spoji func(a, b string) string) {
	v := u.Upisano[iz]
	if v == "" {
		return
	}
	switch prije := u.Upisano[uPolje]; {
	case prije == "":
	case u.Neispravno[iz] || u.Neispravno[uPolje]:
		v = prije + " + " + v // „1.500” se ne zbraja kao 1,5: vide se oba upisa
	default:
		v = spoji(prije, v)
	}
	u.Upisano[uPolje] = v
	if u.Neispravno[iz] {
		u.Neispravno[uPolje] = true
	}
	delete(u.Upisano, iz)
	delete(u.Neispravno, iz)
}

// spojiNapomene spaja dvije napomene; ista se ne ponavlja
func spojiNapomene(a, b string) string {
	if a == b {
		return a
	}
	return a + "; " + b
}

// zbrojiUpisano zbraja dvije upisane količine. Kad jedna nije dobra, ostaju
// obje kako su upisane, da se vidi što treba ispraviti.
func zbrojiUpisano(a, b string) string {
	x, broj := parseBroj(a)
	y, iBroj := parseBroj(b)
	if !broj || !iBroj || x < 0 || y < 0 {
		return a + " + " + b
	}
	return kolicinaHR(x + y)
}
