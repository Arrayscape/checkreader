// Package report is the file format shared by checkeval and checkscore.
package report

import (
	"encoding/json"
	"image"
	"os"

	"github.com/Arrayscape/checkreader"
)

// Result is the detector's outcome for one image.
type Result struct {
	File       string           `json:"file"`
	Error      string           `json:"error,omitempty"`
	Reason     string           `json:"reason,omitempty"` // why no line was found
	Bounds     image.Rectangle  `json:"bounds"`
	Quad       checkreader.Quad `json:"quad"`
	UpsideDown bool             `json:"upside_down,omitempty"`
	Confidence float64          `json:"confidence"`
	Characters string           `json:"characters,omitempty"`
	RoutingOK  bool             `json:"routing_ok"` // a routing number with a valid checksum
	Millis     int64            `json:"ms"`         // while other images are being processed
}

// Found reports whether a line was found.
func (r Result) Found() bool { return r.Error == "" && r.Reason == "" }

// Read loads a report.
func Read(path string) ([]Result, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var res []Result
	return res, json.Unmarshal(data, &res)
}

// Write saves v as JSON, readable only by the user. It replaces the file in one
// step, so an interruption cannot leave half a file.
func Write(path string, v any) error {
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
