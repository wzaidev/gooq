package ecdh

import "math/big"

// Jacobian coordinates represent (X/Z^2, Y/Z^3); Z == 0 is infinity.
type jacobianPoint struct {
	x *big.Int
	y *big.Int
	z *big.Int
}

func infinityPoint() *jacobianPoint {
	return &jacobianPoint{new(big.Int), new(big.Int), new(big.Int)}
}

func (p *jacobianPoint) isInfinity() bool { return p.z.Sign() == 0 }

func (def *curveDefinition) add(a, b *big.Int) *big.Int {
	out := new(big.Int).Add(a, b)
	return out.Mod(out, def.p)
}

func (def *curveDefinition) sub(a, b *big.Int) *big.Int {
	out := new(big.Int).Sub(a, b)
	return out.Mod(out, def.p)
}

func (def *curveDefinition) mul(a, b *big.Int) *big.Int {
	out := new(big.Int).Mul(a, b)
	return out.Mod(out, def.p)
}

func (def *curveDefinition) sqr(a *big.Int) *big.Int { return def.mul(a, a) }
func (def *curveDefinition) twice(a *big.Int) *big.Int {
	return def.add(a, a)
}

func (def *curveDefinition) eight(a *big.Int) *big.Int {
	return def.twice(def.twice(def.twice(a)))
}

// double implements dbl-2009-l for a = 0, the secp192k1 case.
func (def *curveDefinition) double(p *jacobianPoint) *jacobianPoint {
	if p.isInfinity() || p.y.Sign() == 0 {
		return infinityPoint()
	}
	a := def.sqr(p.x)
	b := def.sqr(p.y)
	c := def.sqr(b)
	d := def.twice(def.sub(def.sub(def.sqr(def.add(p.x, b)), a), c))
	e := def.add(def.twice(a), a)
	z := def.twice(def.mul(p.y, p.z))
	x := def.sub(def.sub(def.sqr(e), d), d)
	y := def.sub(def.mul(e, def.sub(d, x)), def.eight(c))
	return &jacobianPoint{x: x, y: y, z: z}
}

// addMixed adds an affine point to a Jacobian point. It also handles the
// equal-point and inverse-point exceptional cases.
func (def *curveDefinition) addMixed(p *jacobianPoint, qx, qy *big.Int) *jacobianPoint {
	if p.isInfinity() {
		return &jacobianPoint{x: new(big.Int).Set(qx), y: new(big.Int).Set(qy), z: big.NewInt(1)}
	}
	zSquared := def.sqr(p.z)
	h := def.sub(def.mul(qx, zSquared), p.x)
	r := def.sub(def.mul(qy, def.mul(p.z, zSquared)), p.y)
	if h.Sign() == 0 {
		if r.Sign() == 0 {
			return def.double(p)
		}
		return infinityPoint()
	}
	hSquared := def.sqr(h)
	hCubed := def.mul(h, hSquared)
	u1hSquared := def.mul(p.x, hSquared)
	z := def.mul(p.z, h)
	x := def.sub(def.sub(def.sub(def.sqr(r), hCubed), u1hSquared), u1hSquared)
	y := def.sub(def.mul(r, def.sub(u1hSquared, x)), def.mul(p.y, hCubed))
	return &jacobianPoint{x: x, y: y, z: z}
}

func (def *curveDefinition) selectPoint(a, b *jacobianPoint, choice int) *jacobianPoint {
	return &jacobianPoint{
		x: selectBigInt(a.x, b.x, choice, def.byteSize),
		y: selectBigInt(a.y, b.y, choice, def.byteSize),
		z: selectBigInt(a.z, b.z, choice, def.byteSize),
	}
}

func (def *curveDefinition) toAffine(p *jacobianPoint) (*big.Int, *big.Int) {
	if p.isInfinity() {
		return nil, nil
	}
	zInverse := new(big.Int).ModInverse(p.z, def.p)
	if zInverse == nil {
		return nil, nil
	}
	zInverseSquared := def.sqr(zInverse)
	x := def.mul(p.x, zInverseSquared)
	zInverseCubed := def.mul(zInverseSquared, zInverse)
	y := def.mul(p.y, zInverseCubed)
	return x, y
}

// scalarMult uses a fixed-width loop and constant-time selection of the scalar
// bit. P-256 uses the standard library's constant-time implementation instead;
// math/big field arithmetic for secp192k1 is not itself constant-time.
func (def *curveDefinition) scalarMult(scalar, x, y *big.Int) (*big.Int, *big.Int) {
	acc := infinityPoint()
	for bit := def.byteSize*8 - 1; bit >= 0; bit-- {
		doubled := def.double(acc)
		added := def.addMixed(doubled, x, y)
		acc = def.selectPoint(doubled, added, int(scalar.Bit(bit)))
	}
	return def.toAffine(acc)
}

func (def *curveDefinition) scalarBaseMult(scalar *big.Int) (*big.Int, *big.Int) {
	return def.scalarMult(scalar, def.gx, def.gy)
}
