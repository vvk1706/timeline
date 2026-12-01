// Package naturalearth embeds the Natural Earth base layer (public domain).
package naturalearth

import _ "embed"

// Countries is ne_110m_admin_0_countries as GeoJSON.
//
//go:embed countries.geojson
var Countries []byte
