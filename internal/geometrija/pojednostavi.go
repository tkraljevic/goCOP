package geometrija

import "math"

// Pojednostavi izbacuje točke crte koje od spojnice susjednih zadržanih
// točaka odstupaju manje od eps (Douglas–Peucker). Eps je u stupnjevima,
// kao i koordinate; prva i zadnja točka uvijek ostaju. Crta s manje od tri
// točke vraća se kakva jest.
func Pojednostavi(tocke [][2]float64, eps float64) [][2]float64 {
	if len(tocke) < 3 {
		return append([][2]float64(nil), tocke...)
	}
	zadrzi := make([]bool, len(tocke))
	zadrzi[0], zadrzi[len(tocke)-1] = true, true
	stog := [][2]int{{0, len(tocke) - 1}}
	for len(stog) > 0 {
		od, do := stog[len(stog)-1][0], stog[len(stog)-1][1]
		stog = stog[:len(stog)-1]
		i, d := najdaljaTocka(tocke, od, do)
		if d > eps {
			zadrzi[i] = true
			stog = append(stog, [2]int{od, i}, [2]int{i, do})
		}
	}
	out := make([][2]float64, 0, len(tocke)/2+2)
	for i, t := range tocke {
		if zadrzi[i] {
			out = append(out, t)
		}
	}
	return out
}

// najdaljaTocka je točka između od i do najdalja od njihove spojnice
func najdaljaTocka(tocke [][2]float64, od, do int) (int, float64) {
	a, b := tocke[od], tocke[do]
	dx, dy := b[0]-a[0], b[1]-a[1]
	duljina := math.Hypot(dx, dy)
	najdalja, najvise := od, -1.0
	for i := od + 1; i < do; i++ {
		p := tocke[i]
		d := math.Hypot(p[0]-a[0], p[1]-a[1])
		if duljina > 0 {
			d = math.Abs(dy*(p[0]-a[0])-dx*(p[1]-a[1])) / duljina
		}
		if d > najvise {
			najdalja, najvise = i, d
		}
	}
	return najdalja, najvise
}
