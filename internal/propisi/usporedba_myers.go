package propisi

// Usporedba dvaju nizova riječi Myersovim postupkom („An O(ND) Difference
// Algorithm and Its Variations”, 1986.) s raspolavljanjem: vrijeme je
// O((N+M)·D), a memorija linearna, gdje je D broj izbrisanih i dodanih
// riječi. Za iste nizove riječi ishod je uvijek isti.

// usporedbaRijeci uspoređuje nizove brojeva riječi a i b. duljA i duljB su
// zbrojevi duljina riječi, a prijelomiA zbrojevi prijeloma retka u a (vidi
// duljine), za čišćenje sitnih jednakosti; razmak i prijelom su brojevi
// riječi „ ” i „\n”.
type usporedbaRijeci struct {
	a, b             []int
	duljA, duljB     []int
	prijelomiA       []int
	razmak, prijelom int
	parovi           []par // jednake riječi, redom
}

// par su indeksi jednake riječi u a i u b.
type par struct{ a, b int }

// usporedi traži jednake riječi u a[a0:a1] i b[b0:b1]: zajednički početak i
// kraj odmah, a ostatak raspolavlja.
func (u *usporedbaRijeci) usporedi(a0, a1, b0, b1 int) {
	p := u.isti(a0, b0, min(a1-a0, b1-b0), 1)
	u.dodajParove(a0, b0, p)
	a0, b0 = a0+p, b0+p
	s := u.isti(a1-1, b1-1, min(a1-a0, b1-b0), -1)
	if x, y, ok := u.raspolovi(a0, a1-s, b0, b1-s); ok {
		u.usporedi(a0, x, b0, y)
		u.usporedi(x, a1-s, y, b1-s)
	}
	u.dodajParove(a1-s, b1-s, s)
}

// isti broji jednake riječi od a0 i b0 u smjeru korak, najviše do.
func (u *usporedbaRijeci) isti(a0, b0, do, korak int) int {
	n := 0
	for n < do && u.a[a0+n*korak] == u.b[b0+n*korak] {
		n++
	}
	return n
}

func (u *usporedbaRijeci) dodajParove(a0, b0, n int) {
	for i := range n {
		u.parovi = append(u.parovi, par{a0 + i, b0 + i})
	}
}

// raspolovi traži točku u kojoj se najkraći put promjena iz početka
// susreće s onim iz kraja; nizovi se dalje uspoređuju lijevo i desno od nje.
// Bez ijedne jednake riječi točke nema.
func (u *usporedbaRijeci) raspolovi(a0, a1, b0, b1 int) (int, int, bool) {
	if a0 == a1 || b0 == b1 {
		return 0, 0, false
	}
	r := novoRaspolavljanje(u, a0, b0, a1-a0, b1-b0)
	for d := range r.najvise {
		if x, y, ok := r.naprijed(d); ok {
			return a0 + x, b0 + y, true
		}
		if x, y, ok := r.natrag(d); ok {
			return a0 + x, b0 + y, true
		}
	}
	return 0, 0, false
}

// raspolavljanje su putovi iz početka (vn) i iz kraja (vk): za dijagonalu
// k najdalji x do kojeg put od d promjena stiže. Granice (od, do) sužavaju
// dijagonale koje su izašle iz nizova.
type raspolavljanje struct {
	u                     *usporedbaRijeci
	a0, b0, n, m          int
	najvise, pomak, delta int
	neparno               bool
	vn, vk                []int
	nOd, nDo, kOd, kDo    int
}

func novoRaspolavljanje(u *usporedbaRijeci, a0, b0, n, m int) *raspolavljanje {
	najvise := (n + m + 1) / 2
	r := &raspolavljanje{u: u, a0: a0, b0: b0, n: n, m: m, najvise: najvise, pomak: najvise,
		delta: n - m, neparno: (n-m)%2 != 0, vn: make([]int, 2*najvise+2), vk: make([]int, 2*najvise+2)}
	for i := range r.vn {
		r.vn[i], r.vk[i] = -1, -1
	}
	r.vn[najvise+1], r.vk[najvise+1] = 0, 0
	return r
}

// naprijed produžuje putove iz početka za jednu promjenu.
func (r *raspolavljanje) naprijed(d int) (int, int, bool) {
	for k := -d + r.nOd; k <= d-r.nDo; k += 2 {
		x := r.korak(r.vn, k, d)
		y := x - k
		n := r.u.isti(r.a0+x, r.b0+y, min(r.n-x, r.m-y), 1)
		x, y = x+n, y+n
		r.vn[r.pomak+k] = x
		switch {
		case x > r.n:
			r.nDo += 2
		case y > r.m:
			r.nOd += 2
		case r.neparno && r.susretNaprijed(k, x):
			return x, y, true
		}
	}
	return 0, 0, false
}

// natrag produžuje putove iz kraja za jednu promjenu; x i y se ovdje broje
// od kraja nizova.
func (r *raspolavljanje) natrag(d int) (int, int, bool) {
	for k := -d + r.kOd; k <= d-r.kDo; k += 2 {
		x := r.korak(r.vk, k, d)
		y := x - k
		n := r.u.isti(r.a0+r.n-x-1, r.b0+r.m-y-1, min(r.n-x, r.m-y), -1)
		x, y = x+n, y+n
		r.vk[r.pomak+k] = x
		switch {
		case x > r.n:
			r.kDo += 2
		case y > r.m:
			r.kOd += 2
		case !r.neparno:
			if x1, y1, ok := r.susretNatrag(k, x); ok {
				return x1, y1, true
			}
		}
	}
	return 0, 0, false
}

// korak je x na dijagonali k nakon jedne promjene više: dodavanje sa
// susjedne dijagonale iznad ili brisanje s one ispod, što stiže dalje.
func (r *raspolavljanje) korak(v []int, k, d int) int {
	i := r.pomak + k
	if k == -d || (k != d && v[i-1] < v[i+1]) {
		return v[i+1]
	}
	return v[i-1] + 1
}

// susretNaprijed javlja je li put iz početka na dijagonali k stigao do puta
// iz kraja.
func (r *raspolavljanje) susretNaprijed(k, x int) bool {
	j := r.pomak + r.delta - k
	return j >= 0 && j < len(r.vk) && r.vk[j] != -1 && x >= r.n-r.vk[j]
}

// susretNatrag javlja je li put iz kraja na dijagonali k stigao do puta iz
// početka i daje točku susreta na putu iz početka.
func (r *raspolavljanje) susretNatrag(k, x int) (int, int, bool) {
	j := r.pomak + r.delta - k
	if j < 0 || j >= len(r.vn) || r.vn[j] == -1 {
		return 0, 0, false
	}
	x1 := r.vn[j]
	return x1, x1 - (j - r.pomak), x1 >= r.n-x
}
