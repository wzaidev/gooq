package signer

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/bits"
)

var pureRoundKeys = [40]uint32{
	0x66ac93f8, 0x8f601781, 0xba6e820d, 0x87df9af1,
	0xd5397749, 0x13887449, 0x9a4d5c06, 0xb960a209,
	0xf9a6a9e5, 0x864dfdac, 0x03ceb419, 0x8a661998,
	0x07223690, 0xe26b5c40, 0x72d305c7, 0x716a747f,
	0x432c4fde, 0xfaef04e9, 0x9dd150dc, 0xf8729690,
	0x2c53dc5f, 0x89024693, 0xd20bb2ad, 0x45157097,
	0x6092bb57, 0x56a3df77, 0xe5b00e0f, 0xbf1f3ff9,
	0x24beeeff, 0xb271beb3, 0x469d7059, 0xca2e4c1d,
	0x5ece3eba, 0x1d0435d9, 0x8cbae76b, 0xcc24a2d9,
	0x89b752b2, 0x9c9ccf85, 0xe985079b, 0x6d543295,
}

const pureSBoxHex = "" +
	"ef010fd83281e66cae8f0efa3c13e9f0c51979eb55e7fe3cf309ae8c37bec8bd" +
	"fd842705f13f11797babeebbc67177440168b552abaeddbe0620a1716713e6c9" +
	"52dfd0b3fe7b3f3debc6016d0e32d025b90f32c471e6c4e31df1de3febc6016d" +
	"527fd6bdae18d72fba055bf3d8b3cc5298db05942eaecd4bae81e17be616d3dc" +
	"ee555271de6c688c6fe7fdb67e0bf10f558bac7ea884a4091ed6ff5eeec3a365" +
	"75b5e71988b9b40dabaeddbe0620a17152dfd0b30e32d025d2ae217f6713e6c9" +
	"0168b552b3ff9ca10a5213a89b540224b55de120716b7b667117c4552421c55b" +
	"f69de7e67414f6d0f1a308886c0e9b7ee9f168ba2bbd3d7a82bd5d79f66c4711" +
	"4d29c9fc9b0bae2f828fb0a497b569df0b2c1c97c646af71352c548863949e64" +
	"afceec67cdea191dd9db88f7221d1c4c14820adaae39eb74d772d16317698881" +
	"adfe5bcd0bc95923eb84a2ee692deead39ecda533e43356366a8a7472e3939df" +
	"0ddb1a6dc472a857e951a676da4fd938b2a91549d76837443e5f4089c5fe63aa" +
	"ef093a4647022f58d93a5f5c4379a3887afce9d499a705df5f6e37836eaaebdf" +
	"810bd5282a87430d05d1cd648f400c235c828207d1053319ac2fdb57c67acec9" +
	"d5774988e4092fcd0ea9da1a02698498ef92e9cba766f37f822f2947b976a1a7" +
	"1a2cb8d94cef9797353f5fcd40a43e170b737e9ba4e92f8f3e7635ec5b43842a" +
	"54e6ec43ea73e085b912878981130bdbad0fafd26fa25cf905f4c4651130e248" +
	"f8d066a9cf9c0c246301391cb271c2cce6b1b33701b4bd30c5c3c1718313207e" +
	"67ae03ac5cd8b550d2f208008790d9e18209ea2228e0359b4752f79cd2f20800" +
	"3798a116c415694ad1a9d77d43707b6797f3a926b7c44268b973b863bbe4950a" +
	"256fef1ffd2d317f53a2f8d3e9c6ceeca491b0a029d0e3f4be455b2b3927144f" +
	"dec7cbe502fc079401b4bd30c5c3c17167ae03ac8790d9e1fb990e988313207e" +
	"e6b1b337ac5f74c1e7378f2961864b6eb306b8c31f6ad8582855353d4cfaadd7" +
	"7636cbbba64192d9ce148b3c2d8734a00bce3144c8163b51774806af9285d40c" +
	"3ba22f33b63999ef81985f18ec514a0a49192c350298cd266401f3632972574c" +
	"ad1a058d8fa73d5bf70b6e7949660d434062391b542e7788a5afa32f4721b34c" +
	"eccd7e5ab54b225c1734ac8f2971b759515f0bc519b9f0d92a4d1a4744cf9b1d" +
	"6d05e585d5ce43384f69cb3c49b23c8fc602a8af143694da9a92a9c963a684ec" +
	"9e8f99eb51d1ef2d73d1c489c9f56423682e46092a173590b00e14de2c333d1a" +
	"53a467e07aa35a7a97aa7f5968db7658e9a7ee695524fe0d41e4c56cc0378381" +
	"07829888a19b16d781821a3e6ed97c0c3926fc8838adee217f87adb5d4e81c28" +
	"3ab833ac2a6adfea3edcd6a7dad19754ae7253c4d91c743e15cedd3feb76df19"

var pureMDSTables [4][256]uint32

func pureGFMul(a, b uint32) uint32 {
	var result uint32
	for b != 0 {
		if b&1 != 0 {
			result ^= a
		}
		b >>= 1
		a <<= 1
		if a&0x100 != 0 {
			a ^= 0x169
		}
	}
	return result
}

func init() {
	sboxes, err := hex.DecodeString(pureSBoxHex)
	if err != nil || len(sboxes) != 1024 {
		panic("invalid embedded pure Twofish S-boxes")
	}
	for i := 0; i < 256; i++ {
		s0 := uint32(sboxes[i])
		s1 := uint32(sboxes[256+i])
		s2 := uint32(sboxes[512+i])
		s3 := uint32(sboxes[768+i])
		e0, e1, e2, e3 := pureGFMul(0xef, s0), pureGFMul(0xef, s1), pureGFMul(0xef, s2), pureGFMul(0xef, s3)
		f0, f1, f2, f3 := pureGFMul(0x5b, s0), pureGFMul(0x5b, s1), pureGFMul(0x5b, s2), pureGFMul(0x5b, s3)
		pureMDSTables[0][i] = s0 | f0<<8 | e0<<16 | e0<<24
		pureMDSTables[1][i] = e1 | e1<<8 | f1<<16 | s1<<24
		pureMDSTables[2][i] = f2 | e2<<8 | s2<<16 | e2<<24
		pureMDSTables[3][i] = f3 | s3<<8 | e3<<16 | f3<<24
	}
}

func pureTwofishG(value uint32) uint32 {
	return pureMDSTables[0][uint8(value)] ^
		pureMDSTables[1][uint8(value>>8)] ^
		pureMDSTables[2][uint8(value>>16)] ^
		pureMDSTables[3][uint8(value>>24)]
}

func pureEncryptFinalRaw(input []byte) ([]byte, error) {
	if len(input) != 46 || input[45] != 0 {
		return nil, errors.New("signer: invalid internal final boundary")
	}
	var plaintext [48]byte
	copy(plaintext[:], input)
	plaintext[46], plaintext[47] = 2, 2
	chain := [4]uint32{0x043f043f, 0x011d0707, 0x30060107, 0x0465263f}
	output := make([]byte, 48)
	for block := 0; block < 3; block++ {
		var x [4]uint32
		for i := 0; i < 4; i++ {
			offset := block*16 + i*4
			x[i] = binary.LittleEndian.Uint32(plaintext[offset:offset+4]) ^ chain[i] ^ pureRoundKeys[i]
		}
		for roundPair := 0; roundPair < 8; roundPair++ {
			key := 8 + 4*roundPair
			t0 := pureTwofishG(x[0])
			t1 := pureTwofishG(bits.RotateLeft32(x[1], 8))
			x[2] = bits.RotateLeft32(x[2]^(t0+t1+pureRoundKeys[key]), -1)
			x[3] = bits.RotateLeft32(x[3], 1) ^ (t0 + 2*t1 + pureRoundKeys[key+1])
			t0 = pureTwofishG(x[2])
			t1 = pureTwofishG(bits.RotateLeft32(x[3], 8))
			x[0] = bits.RotateLeft32(x[0]^(t0+t1+pureRoundKeys[key+2]), -1)
			x[1] = bits.RotateLeft32(x[1], 1) ^ (t0 + 2*t1 + pureRoundKeys[key+3])
		}
		chain = [4]uint32{
			x[2] ^ pureRoundKeys[4], x[3] ^ pureRoundKeys[5],
			x[0] ^ pureRoundKeys[6], x[1] ^ pureRoundKeys[7],
		}
		for i := 0; i < 4; i++ {
			binary.LittleEndian.PutUint32(output[block*16+i*4:], chain[i])
		}
	}
	return output, nil
}
