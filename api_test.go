package gooq

import "testing"

func TestUnifiedFacadeExports(t *testing.T) {
	var _ *PCClient
	var _ *AndroidBot
	var _ = NewPC
	var _ = NewAndroidBot
}
