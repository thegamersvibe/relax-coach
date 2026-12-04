//go:build !windows

package upload

func platformTokenCodec() tokenCodec { return tokenCodec{} }
