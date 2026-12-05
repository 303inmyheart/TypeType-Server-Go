package plugins

import (
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"
)

type refFunction struct {
	name, capability string
	in, out          any
}

var refFunctions = []refFunction{
	{FnInfo, "always", nil, Manifest{}},
	{FnSearch, FnSearch, SearchRequest{}, SearchPage{}},
	{FnVideo, FnVideo, URLRequest{}, Video{}},
	{FnChannel, FnChannel, URLRequest{}, Channel{}},
	{FnComments, FnComments, URLRequest{}, CommentPage{}},
	{FnTrending, FnTrending, PageRequest{}, VideoPage{}},
	{FnResolveURL, "optional", URLRequest{}, Resolved{}},
}

var refTypes = []any{
	Manifest{}, Network{}, Setting{}, Test{}, SearchRequest{}, URLRequest{}, PageRequest{}, SearchPage{}, VideoPage{},
	VideoItem{}, ChannelItem{}, Video{}, Streams{}, StreamFile{}, Subtitle{}, Channel{}, CommentPage{}, Comment{},
	Resolved{}, PluginReport{}, FetchRequest{}, FetchResponse{}, KVSet{},
}

// Reference writes the protocol reference in Markdown from the types the server decodes, so the published
// reference cannot drift from the code.
func Reference(w io.Writer) {
	fmt.Fprintf(w, "## Functions\n\nProtocol version %d. Each export reads one JSON object and writes `{\"ok\": result}` or `{\"error\": PluginReport}`.\n\n", API)
	fmt.Fprintln(w, "| Export | Declared by | Input | Result |\n| --- | --- | --- | --- |")
	for _, f := range refFunctions {
		in := "nothing"
		if f.in != nil {
			in = refName(reflect.TypeOf(f.in))
		}
		fmt.Fprintf(w, "| `%s` | %s | %s | %s |\n", f.name, f.capability, in, refName(reflect.TypeOf(f.out)))
	}
	fmt.Fprintln(w, "\n## Values")
	values := [][2]string{
		{"Capabilities", strings.Join(Capabilities, ", ")},
		{"Setting types", strings.Join([]string{SettingString, SettingList, SettingBool}, ", ")},
		{"Report codes", strings.Join([]string{ReportNotFound, ReportBlocked, ReportUnavailable, ReportBadInput, ReportUnsupported}, ", ")},
		{"Stream file kinds", strings.Join([]string{FileMuxed, FileVideo, FileAudio}, ", ")},
		{"Link kinds", strings.Join([]string{KindVideo, KindChannel, KindUnknown}, ", ")},
	}
	fmt.Fprintln(w, "\n| Name | Values |\n| --- | --- |")
	for _, v := range values {
		fmt.Fprintf(w, "| %s | `%s` |\n", v[0], strings.ReplaceAll(v[1], ", ", "`, `"))
	}
	fmt.Fprintln(w, "\n## Limits\n\n| Limit | Value |\n| --- | --- |")
	limits := [][2]string{
		{"Time per call", refDuration(defaultCallTime)},
		{"Memory per instance", fmt.Sprintf("%d MiB", defaultMaxPages*64/1024)},
		{"Instances per plugin", fmt.Sprint(defaultInstances)},
		{"Requests per call", fmt.Sprint(maxFetchesPerCall)},
		{"Requests per batch", fmt.Sprint(maxFetchBatch)},
		{"Time per request", refDuration(fetchTimeout)},
		{"Response size", fmt.Sprintf("%d MiB", maxFetchBytes>>20)},
		{"Redirects", fmt.Sprint(maxRedirects)},
		{"Store key length", fmt.Sprint(maxKVKey)},
		{"Store value size", fmt.Sprintf("%d KiB", maxKVValue>>10)},
		{"Store lifetime", fmt.Sprintf("%s by default, %s at most", refDuration(defaultKVTTL), refDuration(maxKVTTL))},
		{"Store writes", fmt.Sprintf("%d per minute", kvWritesPerMin)},
		{"Hosts per network list", fmt.Sprint(maxHosts)},
		{"Settings", fmt.Sprint(maxSettings)},
		{"Manifest tests", fmt.Sprint(maxTests)},
	}
	for _, l := range limits {
		fmt.Fprintf(w, "| %s | %s |\n", l[0], l[1])
	}
	fmt.Fprintln(w, "\n## Types\n\nA field marked optional may be left out; every other field must be present.")
	for _, v := range refTypes {
		t := reflect.TypeOf(v)
		fmt.Fprintf(w, "\n### %s\n\n| Field | Type | Required |\n| --- | --- | --- |\n", t.Name())
		refFields(w, t)
	}
}

func refFields(w io.Writer, t reflect.Type) {
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			refFields(w, f.Type)
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		required := "yes"
		if strings.Contains(opts, "omitempty") {
			required = "optional"
		}
		fmt.Fprintf(w, "| `%s` | %s | %s |\n", name, refName(f.Type), required)
	}
}

func refDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%d h", d/time.Hour)
	}
	return fmt.Sprintf("%d s", d/time.Second)
}

func refName(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int32, reflect.Int64, reflect.Uint32:
		return "integer"
	case reflect.Slice:
		return "list of " + refName(t.Elem())
	case reflect.Map:
		return "object of " + refName(t.Elem())
	case reflect.Pointer:
		return refName(t.Elem())
	case reflect.Interface:
		return "any JSON"
	case reflect.Struct:
		return "[" + t.Name() + "](#" + strings.ToLower(t.Name()) + ")"
	}
	return t.String()
}
