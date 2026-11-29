package main

import (
	"crypto/ecdh"
	"testing"
)

// Vettore di prova RFC 8291, Appendice A
func TestRFC8291(t *testing.T) {
	asD, _ := decodeB64("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")
	as, err := ecdh.P256().NewPrivateKey(asD)
	if err != nil {
		t.Fatal(err)
	}
	uaPub, _ := decodeB64("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4")
	salt, _ := decodeB64("DGv6ra1nlYgDCS1FRnbzlw")
	auth, _ := decodeB64("BTBZMqHH6r4Tts7J_aSIgg")
	out, err := encryptPush([]byte("When I grow up, I want to be a watermelon"), uaPub, auth, as, salt)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := b64u.EncodeToString(out); got != want {
		t.Fatalf("cifratura diversa dal vettore RFC 8291:\n%s", got)
	}
}
