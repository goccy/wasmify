package main

import (
	"strings"
	"testing"
)

// TestWriteDecode_OwnedRepeatedHandles pins how a method's repeated handle
// result is wrapped: elements the bridge handed over (wasm_owned_result)
// get the finalizer that frees them; borrowed elements stay views. Both
// keep the receiver alive, since an element may point back into it.
func TestWriteDecode_OwnedRepeatedHandles(t *testing.T) {
	for _, tc := range []struct {
		name    string
		result  fieldInfo
		want    []string
		mustNot []string
	}{
		{
			name:    "owned concrete",
			result:  fieldInfo{fieldNum: 1, isHandle: true, isRepeated: true, handleName: "Widget", goType: "[]*Widget", ownedResult: true},
			want:    []string{"newWidget(p)", "setKeepAlive(h)"},
			mustNot: []string{"NoFinalizer"},
		},
		{
			name:   "borrowed concrete",
			result: fieldInfo{fieldNum: 1, isHandle: true, isRepeated: true, handleName: "Widget", goType: "[]*Widget"},
			want:   []string{"newWidgetNoFinalizer(p)", "setKeepAlive(h)"},
		},
		{
			name:   "owned abstract",
			result: fieldInfo{fieldNum: 1, isHandle: true, isRepeated: true, isAbstract: true, handleName: "Node", goType: "[]NodeNode", ownedResult: true},
			want:   []string{"resolveAbstractHandle(p)", "ownHandle(v)", "setKeepAlive(h)"},
		},
		{
			name:    "borrowed abstract",
			result:  fieldInfo{fieldNum: 1, isHandle: true, isRepeated: true, isAbstract: true, handleName: "Node", goType: "[]NodeNode"},
			want:    []string{"resolveAbstractHandle(p)", "setKeepAlive(h)"},
			mustNot: []string{"ownHandle"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			writeDecode(&b, tc.result, "Owner")
			got := b.String()
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("decode lacks %q:\n%s", w, got)
				}
			}
			for _, w := range tc.mustNot {
				if strings.Contains(got, w) {
					t.Errorf("decode has %q:\n%s", w, got)
				}
			}
		})
	}
}
