package propisi

// niz su uzastopne riječi: jednake (a0:a1 u a je b0:b1 u b) ili promjena
// (a0:a1 izbrisano, b0:b1 dodano; jedno od njih smije biti prazno).
type niz struct {
	isti           bool
	a0, a1, b0, b1 int
}

// nizovi su naizmjence jednaki i promijenjeni nizovi koji pokrivaju oba
// niza riječi. Čisto dodavanje ili brisanje pomiče se na početak retka ili
// riječi, a sitne jednakosti između promjena pripadaju promjeni.
func (u *usporedbaRijeci) nizovi() []niz {
	u.usporedi(0, len(u.a), 0, len(u.b))
	var nn []niz
	i, j := 0, 0
	for _, p := range u.parovi {
		nn = spoji(nn, niz{a0: i, a1: p.a, b0: j, b1: p.b})
		nn = spoji(nn, niz{isti: true, a0: p.a, a1: p.a + 1, b0: p.b, b1: p.b + 1})
		i, j = p.a+1, p.b+1
	}
	nn = spoji(nn, niz{a0: i, a1: len(u.a), b0: j, b1: len(u.b)})
	for k := range nn {
		if !nn[k].isti {
			u.pomakni(nn, k)
		}
	}
	out := make([]niz, 0, len(nn))
	for _, x := range nn {
		out = u.dodajNiz(out, x)
	}
	return out
}

// spoji dodaje niz na kraj: prazan se preskače, a niz iste vrste kao
// zadnji produžuje ga.
func spoji(nn []niz, x niz) []niz {
	if x.a0 == x.a1 && x.b0 == x.b1 {
		return nn
	}
	if k := len(nn) - 1; k >= 0 && nn[k].isti == x.isti {
		nn[k].a1, nn[k].b1 = x.a1, x.b1
		return nn
	}
	return append(nn, x)
}

// dodajNiz spaja niz na kraj, a sitnu jednakost između dviju promjena
// spaja s njima u jednu promjenu.
func (u *usporedbaRijeci) dodajNiz(nn []niz, x niz) []niz {
	nn = spoji(nn, x)
	for k := len(nn); k >= 3 && !nn[k-1].isti && u.sitno(nn[k-3], nn[k-2], nn[k-1]); k = len(nn) {
		nn = append(nn[:k-3], niz{a0: nn[k-3].a0, a1: nn[k-1].a1, b0: nn[k-3].b0, b1: nn[k-1].b1})
	}
	return nn
}

// sitno javlja je li jednakost između dviju promjena kraća ili jednaka
// svakoj od njih (izbrisanom ili dodanom, što je dulje). Jednakost s
// prijelomom retka nije sitna, pa promjene ostaju u svom stavku ili točki.
func (u *usporedbaRijeci) sitno(lijevo, isti, desno niz) bool {
	if u.prijelomiA[isti.a1] > u.prijelomiA[isti.a0] {
		return false
	}
	d := u.duljA[isti.a1] - u.duljA[isti.a0]
	return d <= u.duljinaPromjene(lijevo) && d <= u.duljinaPromjene(desno)
}

func (u *usporedbaRijeci) duljinaPromjene(x niz) int {
	return max(u.duljA[x.a1]-u.duljA[x.a0], u.duljB[x.b1]-u.duljB[x.b0])
}

// pomakni pomiče čisto dodavanje ili brisanje nn[k] između dviju
// jednakosti kroz njih, kad su riječi iste („(2) Čuvar ” dodano iza
// „(2) Čuvar ” isto je kao ispred), na mjesto koje najbolje pada na početak
// retka ili riječi. Jednakost koja ostane prazna poslije nestaje.
func (u *usporedbaRijeci) pomakni(nn []niz, k int) {
	s, lo, hi, ok := u.strana(nn, k)
	if !ok {
		return
	}
	lijevo, desno := nn[k-1].a1-nn[k-1].a0, nn[k+1].a1-nn[k+1].a0
	od := 0
	for od < lijevo && s[hi-1-od] == s[lo-1-od] {
		od++
	}
	najbolji := -od
	for t := -od + 1; t <= desno && s[lo+t-1] == s[hi+t-1]; t++ {
		if u.ocjena(s, lo+t, hi+t) > u.ocjena(s, lo+najbolji, hi+najbolji) {
			najbolji = t
		}
	}
	nn[k-1].a1, nn[k-1].b1 = nn[k-1].a1+najbolji, nn[k-1].b1+najbolji
	nn[k] = niz{a0: nn[k].a0 + najbolji, a1: nn[k].a1 + najbolji, b0: nn[k].b0 + najbolji, b1: nn[k].b1 + najbolji}
	nn[k+1].a0, nn[k+1].b0 = nn[k+1].a0+najbolji, nn[k+1].b0+najbolji
}

// strana je niz riječi i raspon čistog dodavanja ili brisanja nn[k] koje
// ima jednakost s obje strane.
func (u *usporedbaRijeci) strana(nn []niz, k int) ([]int, int, int, bool) {
	x := nn[k]
	switch {
	case k == 0 || k == len(nn)-1:
		return nil, 0, 0, false
	case x.a0 == x.a1:
		return u.b, x.b0, x.b1, true
	case x.b0 == x.b1:
		return u.a, x.a0, x.a1, true
	}
	return nil, 0, 0, false
}

// ocjena je koliko promjena s[lo:hi] pada na granice: početak iza prijeloma
// retka ili na početku teksta vrijedi najviše, iza razmaka manje, a kraj
// pred prijelomom ili razmakom dodaje još malo.
func (u *usporedbaRijeci) ocjena(s []int, lo, hi int) int {
	return 2*u.granica(s, lo-1) + u.granica(s, hi)
}

func (u *usporedbaRijeci) granica(s []int, i int) int {
	switch {
	case i < 0 || i >= len(s) || s[i] == u.prijelom:
		return 2
	case s[i] == u.razmak:
		return 1
	}
	return 0
}
