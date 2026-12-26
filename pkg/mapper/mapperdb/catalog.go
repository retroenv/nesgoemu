// Package mapperdb provides the mapper implementation catalog.
package mapperdb

import (
	"fmt"

	"github.com/retroenv/nesgoemu/pkg/bus"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperbase"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/axrom"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/bnrom"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/camerica"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/cnrom"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/gtrom"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/gxrom"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/minimapper"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/mmc1"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/mmc3"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/mxm1"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/nina003"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/nrom"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/rainbow"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/unrom512"
	"github.com/retroenv/nesgoemu/pkg/mapper/mapperdb/uxrom"
)

// New creates the mapper selected by the cartridge metadata. Each constructor
// checks the submappers that it supports.
func New(base *mapperbase.Base) (bus.Mapper, error) {
	mapperNumber := base.Cartridge().Mapper
	newMapper, ok := constructors[mapperNumber]
	if !ok {
		if metadata := base.Cartridge().NES2; metadata != nil {
			return nil, fmt.Errorf("mapper %d is not supported (NES 2.0 submapper %d)", mapperNumber, metadata.Submapper)
		}

		return nil, fmt.Errorf("mapper %d is not supported", mapperNumber)
	}

	if err := mapperbase.ValidateRAMSizes(base.Cartridge()); err != nil {
		return nil, fmt.Errorf("checking RAM sizes: %w", err)
	}

	return newMapper(base)
}

type constructor func(base *mapperbase.Base) (bus.Mapper, error)

var constructors = map[uint16]constructor{
	0:   nrom.New,
	1:   mmc1.New,
	2:   uxrom.NewOR,
	3:   cnrom.New,
	4:   mmc3.New,
	7:   axrom.New,
	30:  unrom512.New,
	34:  bnrom.New,
	66:  gxrom.New,
	71:  camerica.New,
	79:  nina003.New,
	94:  uxrom.NewUN1,
	111: gtrom.New,
	128: mxm1.New128,
	180: uxrom.NewAND,
	220: minimapper.New,
	232: camerica.NewQuattro,
	682: rainbow.New,
	800: mxm1.New800,
	801: mxm1.New801,
}
