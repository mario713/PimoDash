package imaging

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/mario713/pimodash/internal/errs"
)

const (
	maxSVGWeight   = 8 << 20
	elementWeight  = 64
	styleRuleEntry = 64
	stopWeight     = 32
)

type svgCost struct {
	weight, paints int64
}

func (c svgCost) plus(other svgCost) svgCost {
	return svgCost{
		weight: min(c.weight+other.weight, maxSVGWeight+1),
		paints: min(c.paints+other.paints, maxSVGWeight+1),
	}
}

func (c svgCost) times(count int64) svgCost {
	return svgCost{
		weight: min(c.weight*min(count, maxSVGWeight+1), maxSVGWeight+1),
		paints: min(c.paints*min(count, maxSVGWeight+1), maxSVGWeight+1),
	}
}

type svgElements struct {
	own     svgCost
	classes map[string]int64
}

func (e *svgElements) add(attrs []xml.Attr, size int64) {
	e.own = e.own.plus(svgCost{weight: elementWeight + size, paints: paintReferences(attrs)})
	if class := classOf(attrs); class != "" {
		if e.classes == nil {
			e.classes = map[string]int64{}
		}
		e.classes[class]++
	}
}

func (e *svgElements) merge(other svgElements) {
	e.own = e.own.plus(other.own)
	for class, count := range other.classes {
		if e.classes == nil {
			e.classes = map[string]int64{}
		}
		e.classes[class] += count
	}
}

type svgDefinition struct {
	svgElements
	id   string
	uses []string
}

type svgScope struct {
	inDefs, inGradient, inStyle bool
}

type svgWeigher struct {
	scopes      []svgScope
	all         svgElements
	definition  *svgDefinition
	definitions map[string]*svgDefinition
	uses        []string
	style       strings.Builder
	classes     map[string]svgCost
	rules       int64
	gradients   map[string]*int64
	gradient    *int64
	stops       int64
}

func lastAttribute(attrs []xml.Attr, name string) string {
	value := ""
	for _, attr := range attrs {
		if attr.Name.Local == name {
			value = attr.Value
		}
	}
	return value
}

func classOf(attrs []xml.Attr) string {
	class := ""
	for _, attr := range attrs {
		if strings.ToLower(attr.Name.Local) == "class" {
			class = attr.Value
		}
	}
	return class
}

func paintReferences(attrs []xml.Attr) int64 {
	var count int64
	for _, attr := range attrs {
		count += int64(strings.Count(attr.Value, "url("))
	}
	return count
}

func useTarget(attrs []xml.Attr) (string, bool) {
	return strings.CutPrefix(lastAttribute(attrs, "href"), "#")
}

func (w *svgWeigher) start(element string, attrs []xml.Attr, size int64) {
	scope := w.scopes[len(w.scopes)-1]
	scope.inStyle = element == "style"
	w.scopes = append(w.scopes, scope)
	w.all.add(attrs, size)
	if scope.inDefs && !scope.inGradient && !isGradient(element) {
		w.define(element, attrs, size)
		return
	}
	own := &w.scopes[len(w.scopes)-1]
	switch {
	case element == "defs":
		own.inDefs = true
	case isGradient(element):
		own.inGradient = true
		w.startGradient(attrs)
	case element == "stop" && scope.inGradient:
		*w.gradient++
		w.stops = max(w.stops, *w.gradient)
	case element == "use":
		if target, ok := useTarget(attrs); ok {
			w.uses = append(w.uses, target)
		}
	}
}

func (w *svgWeigher) define(element string, attrs []xml.Attr, size int64) {
	id := lastAttribute(attrs, "id")
	if id != "" {
		w.finishDefinition()
	}
	if w.definition == nil {
		w.definition = &svgDefinition{id: id}
	}
	w.definition.add(attrs, size)
	if element != "use" {
		return
	}
	if target, ok := useTarget(attrs); ok {
		w.definition.uses = append(w.definition.uses, target)
	}
}

func (w *svgWeigher) finishDefinition() {
	finished := w.definition
	if finished == nil {
		return
	}
	w.definition = nil
	known, ok := w.definitions[finished.id]
	if !ok {
		w.definitions[finished.id] = finished
		return
	}
	known.merge(finished.svgElements)
	known.uses = append(known.uses, finished.uses...)
}

func (w *svgWeigher) startGradient(attrs []xml.Attr) {
	w.gradient = new(int64)
	for _, attr := range attrs {
		switch attr.Name.Local {
		case "id":
			w.gradients[attr.Value] = w.gradient
		case "href":
			if id, ok := strings.CutPrefix(attr.Value, "#"); ok {
				if inherited, ok := w.gradients[id]; ok {
					*w.gradient = *inherited
				}
			}
		}
	}
	w.stops = max(w.stops, *w.gradient)
}

func (w *svgWeigher) end(element string) {
	w.scopes = w.scopes[:len(w.scopes)-1]
	switch element {
	case "defs":
		w.finishDefinition()
	case "style":
		w.readRules(w.style.String())
		w.style.Reset()
	}
}

func (w *svgWeigher) readRules(sheet string) {
	for _, rule := range strings.Split(sheet, "}") {
		selectors, declarations, ok := strings.Cut(strings.TrimSpace(rule), "{")
		if !ok {
			continue
		}
		names := strings.Split(selectors, ",")
		entries := int64(len(names)) * int64(strings.Count(declarations, ";")+1)
		w.rules = min(w.rules+entries*styleRuleEntry, maxSVGWeight+1)
		applied := svgCost{weight: int64(len(declarations)), paints: int64(strings.Count(declarations, "url("))}
		for _, name := range names {
			class := strings.TrimPrefix(strings.TrimSpace(name), ".")
			w.classes[class] = w.classes[class].plus(applied)
		}
	}
}

func (w *svgWeigher) cost(elements svgElements) svgCost {
	cost := elements.own
	for class, count := range elements.classes {
		cost = cost.plus(w.classes[class].times(count))
	}
	return cost
}

var errSVGCycle = fmt.Errorf("%w: svg has use elements that refer to each other in a circle", errs.ErrInvalidArgument)

func (w *svgWeigher) total() (svgCost, error) {
	const (
		active = iota + 1
		done
	)
	state := map[string]int{}
	expanded := map[string]svgCost{}
	var expand func(id string) (svgCost, error)
	expand = func(id string) (svgCost, error) {
		definition, ok := w.definitions[id]
		if !ok {
			return svgCost{}, nil
		}
		switch state[id] {
		case active:
			return svgCost{}, errSVGCycle
		case done:
			return expanded[id], nil
		}
		state[id] = active
		cost := w.cost(definition.svgElements)
		for _, use := range definition.uses {
			nested, err := expand(use)
			if err != nil {
				return svgCost{}, err
			}
			cost = cost.plus(nested)
		}
		state[id], expanded[id] = done, cost
		return cost, nil
	}
	total := w.cost(w.all).plus(svgCost{weight: w.rules})
	if total.weight > maxSVGWeight {
		return total, nil
	}
	for _, use := range w.uses {
		repeated, err := expand(use)
		if err != nil {
			return svgCost{}, err
		}
		total = total.plus(repeated)
	}
	return total, nil
}

func weighSVG(clean []byte) (weight, stops int64, err error) {
	w := &svgWeigher{
		scopes:      []svgScope{{}},
		definitions: map[string]*svgDefinition{},
		classes:     map[string]svgCost{},
		gradients:   map[string]*int64{},
	}
	decoder := xml.NewDecoder(bytes.NewReader(clean))
	for {
		before := decoder.InputOffset()
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return 0, 0, fmt.Errorf("imaging: read cleaned svg: %w", err)
		}
		switch token := token.(type) {
		case xml.StartElement:
			w.start(token.Name.Local, token.Attr, decoder.InputOffset()-before)
		case xml.EndElement:
			w.end(token.Name.Local)
		case xml.CharData:
			if w.scopes[len(w.scopes)-1].inStyle {
				w.style.Write(token)
			}
		}
	}
	total, err := w.total()
	if err != nil {
		return 0, 0, err
	}
	return total.weight + total.paints*stopWeight*w.stops, w.stops, nil
}
