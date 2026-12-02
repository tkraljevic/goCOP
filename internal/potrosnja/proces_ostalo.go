//go:build !linux && !darwin && !windows

package potrosnja

// procesSustava na ostalim sustavima ne zna ni vrijeme ni memoriju
func procesSustava() Proces { return Proces{} }
