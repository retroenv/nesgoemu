package mxm1

import (
	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/feature"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
)

var declaredFeatures = []feature.ID{
	feature.PRGBanking,
	feature.CHRBanking,
	feature.CHRSourceSelect,
	feature.LowBankMapping,
	feature.AlternateBank,
	feature.GraphicsReadLatch,
	feature.BlockCopy,
	feature.NameTableBanking,
	feature.PPUWriteBanking,
	feature.ExtendedAttributes,
	feature.RowAttributes,
	feature.BGExtendedMode,
	feature.Metatiles,
	feature.MetatileAnimation,
	feature.GraphicsSets,
	feature.SpriteExtendedMode,
	feature.ScanlineRemap,
	feature.ScanlineIRQ,
	feature.PPUBusTiming,
	feature.PPURegisterCapture,
}

// New800 constructs mapper 800, submapper 0. It uses the NES 2.0 RAM sizes
// when the header is available.
func New800(base *mapperbase.Base) (bus.Mapper, error) {
	return newMapper(base, false)
}
