package imaging

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"

	"github.com/srwiley/oksvg"

	"github.com/mario713/pimodash/internal/errs"
)

var errNotSVG = fmt.Errorf("%w: unrecognised image format", errs.ErrInvalidArgument)

func hasSVGRoot(data []byte) bool {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.CharsetReader = oksvg.NewReaderLabel
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		if start, ok := token.(xml.StartElement); ok {
			return start.Name.Local == "svg"
		}
	}
}

func isGradient(element string) bool {
	return element == "linearGradient" || element == "radialGradient"
}

func isDropped(parent, element string) bool {
	switch {
	case element == "text", element == "tspan", element == "textPath":
		return true
	case parent == "style", parent == "stop":
		return true
	case isGradient(parent):
		return element != "stop"
	}
	return false
}

func plainAttributes(attrs []xml.Attr) []xml.Attr {
	plain := make([]xml.Attr, 0, len(attrs))
	for _, attr := range attrs {
		if attr.Name.Space == "xmlns" || attr.Name == (xml.Name{Local: "xmlns"}) {
			continue
		}
		plain = append(plain, xml.Attr{Name: xml.Name{Local: attr.Name.Local}, Value: attr.Value})
	}
	return plain
}

func sanitizeSVG(data []byte) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.CharsetReader = oksvg.NewReaderLabel
	var (
		clean   bytes.Buffer
		open    []string
		dropped int
		rooted  bool
	)
	encoder := xml.NewEncoder(&clean)
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if !rooted {
				return nil, errNotSVG
			}
			return nil, fmt.Errorf("%w: parse svg: %v", errs.ErrInvalidArgument, err)
		}
		var kept xml.Token
		switch token := token.(type) {
		case xml.StartElement:
			element := token.Name.Local
			if !rooted && element != "svg" {
				return nil, errNotSVG
			}
			rooted = true
			parent := ""
			if len(open) > 0 {
				parent = open[len(open)-1]
			}
			if dropped > 0 || isDropped(parent, element) {
				dropped++
				continue
			}
			open = append(open, element)
			kept = xml.StartElement{Name: xml.Name{Local: element}, Attr: plainAttributes(token.Attr)}
		case xml.EndElement:
			if dropped > 0 {
				dropped--
				continue
			}
			open = open[:len(open)-1]
			kept = xml.EndElement{Name: xml.Name{Local: token.Name.Local}}
		case xml.CharData:
			if dropped > 0 || len(open) == 0 || open[len(open)-1] != "style" {
				continue
			}
			kept = token
		default:
			continue
		}
		if err := encoder.EncodeToken(kept); err != nil {
			return nil, fmt.Errorf("%w: parse svg: %v", errs.ErrInvalidArgument, err)
		}
	}
	if !rooted {
		return nil, errNotSVG
	}
	if err := encoder.Flush(); err != nil {
		return nil, fmt.Errorf("imaging: write svg: %w", err)
	}
	return clean.Bytes(), nil
}
