package main

import (
	"fmt"
	"sort"
)

// obj is a JSON object.
type obj = map[string]any

var ds = obj{"type": "prometheus", "uid": "${datasource}"}

type layout struct {
	x, y, w, h int
}

// grid places panels left to right, wrapping at 24 columns.
type grid struct {
	x, y, rowH int
	id         int
	panels     []obj
}

func (g *grid) nextID() int { g.id++; return g.id }

func (g *grid) place(w, h int) layout {
	if g.x+w > 24 {
		g.x = 0
		g.y += g.rowH
		g.rowH = 0
	}
	l := layout{g.x, g.y, w, h}
	g.x += w
	if h > g.rowH {
		g.rowH = h
	}
	return l
}

func (g *grid) row(title string) {
	if g.x > 0 {
		g.x = 0
		g.y += g.rowH
		g.rowH = 0
	}
	g.panels = append(g.panels, obj{
		"type": "row", "title": title, "id": g.nextID(), "collapsed": false, "panels": []obj{},
		"gridPos": obj{"x": 0, "y": g.y, "w": 24, "h": 1},
	})
	g.y++
}

func (g *grid) add(p obj, w, h int) {
	l := g.place(w, h)
	p["id"] = g.nextID()
	p["gridPos"] = obj{"x": l.x, "y": l.y, "w": l.w, "h": l.h}
	if _, ok := p["datasource"]; !ok {
		p["datasource"] = ds
	}
	g.panels = append(g.panels, p)
}

type target struct {
	expr, legend string
	instant      bool
	format       string // time_series, table, heatmap
}

func q(expr, legend string) target { return target{expr: expr, legend: legend} }

func qi(expr, legend string) target { return target{expr: expr, legend: legend, instant: true} }

func qt(expr string) target { return target{expr: expr, instant: true, format: "table"} }

func qh(expr string) target {
	return target{expr: expr, legend: "{{le}}", instant: true, format: "heatmap"}
}

func targets(ts []target) []obj {
	out := make([]obj, 0, len(ts))
	for i, t := range ts {
		f := t.format
		if f == "" {
			f = "time_series"
		}
		o := obj{
			"datasource": ds, "refId": string(rune('A' + i)), "expr": t.expr, "legendFormat": t.legend,
			"instant": t.instant, "range": !t.instant, "format": f, "editorMode": "code",
		}
		out = append(out, o)
	}
	return out
}

type thr struct {
	color string
	value any // nil for base
}

func thresholds(steps ...thr) obj {
	s := make([]obj, 0, len(steps))
	for _, st := range steps {
		s = append(s, obj{"color": st.color, "value": st.value})
	}
	return obj{"mode": "absolute", "steps": s}
}

// health thresholds for percentages: red < 40, orange < 70, green >= 70.
var pctHealth = thresholds(thr{"red", nil}, thr{"orange", 40}, thr{"green", 70})

var plain = thresholds(thr{"blue", nil})

func fieldConfig(unit string, th obj, extra obj) obj {
	d := obj{"unit": unit, "thresholds": th, "color": obj{"mode": "thresholds"}}
	for k, v := range extra {
		d[k] = v
	}
	return obj{"defaults": d, "overrides": []obj{}}
}

func stat(title, desc, unit string, th obj, ts ...target) obj {
	return obj{
		"type": "stat", "title": title, "description": desc, "targets": targets(ts),
		"fieldConfig": fieldConfig(unit, th, nil),
		"options": obj{
			"reduceOptions": obj{"calcs": []string{"lastNotNull"}, "fields": "", "values": false},
			"colorMode":     "background", "graphMode": "area", "textMode": "auto", "justifyMode": "auto", "orientation": "auto",
		},
	}
}

func timeseries(title, desc, unit string, ts ...target) obj {
	return obj{
		"type": "timeseries", "title": title, "description": desc, "targets": targets(ts),
		"fieldConfig": fieldConfig(unit, plain, obj{
			"color":  obj{"mode": "palette-classic"},
			"custom": obj{"drawStyle": "line", "lineWidth": 2, "fillOpacity": 10, "showPoints": "never", "spanNulls": true},
		}),
		"options": obj{"legend": obj{"displayMode": "list", "placement": "bottom", "showLegend": true}, "tooltip": obj{"mode": "multi", "sort": "desc"}},
	}
}

func stacked(p obj) obj {
	fc := p["fieldConfig"].(obj)["defaults"].(obj)
	fc["custom"].(obj)["stacking"] = obj{"mode": "normal", "group": "A"}
	fc["custom"].(obj)["fillOpacity"] = 40
	return p
}

func bargauge(title, desc, unit string, th obj, horizontal bool, ts ...target) obj {
	orient := "vertical"
	if horizontal {
		orient = "horizontal"
	}
	return obj{
		"type": "bargauge", "title": title, "description": desc, "targets": targets(ts),
		"fieldConfig": fieldConfig(unit, th, obj{"min": 0}),
		"options": obj{
			"reduceOptions": obj{"calcs": []string{"lastNotNull"}, "fields": "", "values": false},
			"orientation":   orient, "displayMode": "gradient", "showUnfilled": true, "valueMode": "color",
			"namePlacement": "auto", "sizing": "auto", "minVizHeight": 16, "maxVizHeight": 300,
		},
	}
}

// histogram renders a classic Prometheus histogram (gauge-style population
// distribution) as bars, one per bucket, de-accumulated by the heatmap format.
// names maps le values to display names; colors maps le values to colours.
func histogram(title, desc, metric, selector string, names, colors map[string]string, extra ...target) obj {
	ts := []target{qh(fmt.Sprintf("sum by (le) (%s_bucket{%s})", metric, selector))}
	ts = append(ts, extra...)
	p := bargauge(title, desc, "short", thresholds(thr{"blue", nil}), false, ts...)
	p["fieldConfig"].(obj)["defaults"].(obj)["color"] = obj{"mode": "fixed", "fixedColor": "blue"}
	var ov []obj
	for _, le := range sortedKeys(names) {
		n := names[le]
		props := []obj{{"id": "displayName", "value": n}}
		if c, ok := colors[le]; ok {
			props = append(props, obj{"id": "color", "value": obj{"mode": "fixed", "fixedColor": c}})
		}
		ov = append(ov, obj{"matcher": obj{"id": "byName", "options": le}, "properties": props})
	}
	p["fieldConfig"].(obj)["overrides"] = ov
	return p
}

func piechart(title, desc, unit string, ts ...target) obj {
	return obj{
		"type": "piechart", "title": title, "description": desc, "targets": targets(ts),
		"fieldConfig": fieldConfig(unit, plain, obj{"color": obj{"mode": "palette-classic"}}),
		"options": obj{
			"reduceOptions": obj{"calcs": []string{"lastNotNull"}, "fields": "", "values": false},
			"pieType":       "donut", "legend": obj{"displayMode": "table", "placement": "right", "showLegend": true, "values": []string{"value"}},
		},
	}
}

// table merges instant table queries on their common labels.
// rename maps "Value #A" style columns to display names.
func table(title, desc string, rename map[string]string, units map[string]string, ts ...target) obj {
	exclude := obj{"Time": true}
	var ov []obj
	for _, col := range sortedKeys(units) {
		unit := units[col]
		ov = append(ov, obj{"matcher": obj{"id": "byName", "options": col}, "properties": []obj{{"id": "unit", "value": unit}}})
	}
	return obj{
		"type": "table", "title": title, "description": desc, "targets": targets(ts),
		"fieldConfig": obj{"defaults": obj{"custom": obj{"align": "auto", "cellOptions": obj{"type": "auto"}}}, "overrides": ov},
		"options":     obj{"showHeader": true, "cellHeight": "sm", "footer": obj{"show": false}},
		"transformations": []obj{
			{"id": "merge", "options": obj{}},
			{"id": "organize", "options": obj{"excludeByName": exclude, "renameByName": rename}},
		},
	}
}

// colorCells colours a table column by thresholds.
func colorCells(p obj, column string, th obj) obj {
	fc := p["fieldConfig"].(obj)
	ov, _ := fc["overrides"].([]obj)
	ov = append(ov, obj{"matcher": obj{"id": "byName", "options": column}, "properties": []obj{
		{"id": "thresholds", "value": th},
		{"id": "custom.cellOptions", "value": obj{"type": "color-background", "mode": "basic"}},
	}})
	fc["overrides"] = ov
	return p
}

func textPanel(content string) obj {
	return obj{"type": "text", "title": "", "options": obj{"mode": "markdown", "content": content}, "datasource": nil}
}

// variable builders

func dsVar() obj {
	return obj{
		"name": "datasource", "label": "Data source", "type": "datasource", "query": "prometheus",
		"current": obj{"selected": true, "text": "Prometheus", "value": "prometheus"}, "hide": 0, "refresh": 1,
		"regex": "", "options": []obj{},
	}
}

func labelVar(name, label, metric, lbl string, multi bool) obj {
	query := fmt.Sprintf("label_values(%s, %s)", metric, lbl)
	return obj{
		"name": name, "label": label, "type": "query", "datasource": ds,
		"definition": query, "query": obj{"query": query, "refId": "PrometheusVariableQueryEditor-VariableQuery", "qryType": 1},
		"refresh": 2, "sort": 1, "multi": multi, "includeAll": true, "allValue": ".*",
		"current": obj{"selected": true, "text": []string{"All"}, "value": []string{"$__all"}}, "hide": 0, "options": []obj{},
	}
}

func dashboard(uid, title, desc string, tags []string, vars []obj, g *grid) obj {
	return obj{
		"uid": uid, "title": title, "description": desc, "tags": append([]string{"dnac2otel", "catalyst-center"}, tags...),
		"editable": true, "graphTooltip": 1, "schemaVersion": 39, "version": 1, "refresh": "1m",
		"time": obj{"from": "now-6h", "to": "now"}, "timezone": "browser",
		"templating":  obj{"list": append([]obj{dsVar()}, vars...)},
		"annotations": obj{"list": []obj{}},
		"links":       []obj{{"title": "dnac2otel", "type": "dashboards", "tags": []string{"dnac2otel"}, "asDropdown": true, "includeVars": false, "keepTime": true}},
		"panels":      g.panels,
	}
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
