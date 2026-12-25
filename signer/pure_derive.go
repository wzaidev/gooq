package signer

import (
	"encoding/binary"
	"math/bits"
)

const pureAlphabet = "\"#$()123456FHRSTabcdef789:>ABCDEEghijk*mnrstuvwxyz"

type pureDerivation struct {
	t [4]byte
	w [5]uint32
}

// pureGLibcRand reproduces glibc TYPE_3 srand/rand initialization and additive
// feedback. The signing chain consumes the first two outputs at index 344.
func pureGLibcRand(seed uint32, output []uint32) {
	if len(output) == 0 {
		return
	}
	if seed == 0 {
		seed = 1
	}
	var pairState [346]uint32
	state := pairState[:]
	if len(output) != 2 {
		state = make([]uint32, 344+len(output))
	}
	state[0] = seed
	previous := int64(int32(seed))
	const modulus int64 = 2147483647
	for index := 1; index < 31; index++ {
		previous = (16807 * previous) % modulus
		if previous < 0 {
			previous += modulus
		}
		state[index] = uint32(previous)
	}
	for index := 31; index < 34; index++ {
		state[index] = state[index-31]
	}
	for index := 34; index < len(state); index++ {
		state[index] = state[index-31] + state[index-3]
	}
	for index := range output {
		output[index] = state[344+index] >> 1
	}
}

func pureDeriveFromRand(r0, r1 uint32) pureDerivation {
	var result pureDerivation
	for index, value := range []uint32{r0, r1} {
		q := pureAlphabet[value%50]
		a := ((q + 0x48) & 0xff) ^ 0x11
		result.t[index] = a
		result.t[index+2] = ((a + 0x26) & 0xff) ^ 0x20
	}

	q := [4]byte{result.t[0] ^ 0x26, result.t[1] ^ 0x4f, result.t[2] ^ 0x39, result.t[3] ^ 0x21}
	key := [8]byte{q[2], q[3], 0x61, 0x24, 0x28, 0x65, q[0], q[1]}

	// RC4 KSA and the first eight PRGA bytes.
	var state [256]byte
	for index := range state {
		state[index] = byte(index)
	}
	j := 0
	for i := 0; i < 256; i++ {
		j = (j + int(state[i]) + int(key[i&7])) & 0xff
		state[i], state[j] = state[j], state[i]
	}
	var r8 [8]byte
	i := 0
	j = 0
	for index := range r8 {
		i = (i + 1) & 0xff
		j = (j + int(state[i])) & 0xff
		state[i], state[j] = state[j], state[i]
		stream := state[(int(state[i])+int(state[j]))&0xff]
		r8[index] = key[index] ^ stream
	}

	initial := [16]uint32{
		0x61707865, 0x3320646e, 0x79622d32, 0x6b206574,
		binary.LittleEndian.Uint32(r8[0:4]), binary.LittleEndian.Uint32(r8[4:8]),
		0, 0, 0, 0, 0, 0, 0, 0,
		0x29e934e3, 0x14b7ba93,
	}
	working := initial
	for round := 0; round < 10; round++ {
		pureChaChaQuarterRound(&working, 0, 4, 8, 12)
		pureChaChaQuarterRound(&working, 1, 5, 9, 13)
		pureChaChaQuarterRound(&working, 2, 6, 10, 14)
		pureChaChaQuarterRound(&working, 3, 7, 11, 15)
		pureChaChaQuarterRound(&working, 0, 5, 10, 15)
		pureChaChaQuarterRound(&working, 1, 6, 11, 12)
		pureChaChaQuarterRound(&working, 2, 7, 8, 13)
		pureChaChaQuarterRound(&working, 3, 4, 9, 14)
	}
	for index := range result.w {
		result.w[index] = working[index] + initial[index]
	}
	return result
}

func pureDeriveFromSeed(seed uint32) pureDerivation {
	var random [2]uint32
	pureGLibcRand(seed, random[:])
	return pureDeriveFromRand(random[0], random[1])
}

func pureChaChaQuarterRound(x *[16]uint32, a, b, c, d int) {
	x[a] += x[b]
	x[d] = bits.RotateLeft32(x[d]^x[a], 16)
	x[c] += x[d]
	x[b] = bits.RotateLeft32(x[b]^x[c], 12)
	x[a] += x[b]
	x[d] = bits.RotateLeft32(x[d]^x[a], 8)
	x[c] += x[d]
	x[b] = bits.RotateLeft32(x[b]^x[c], 7)
}
