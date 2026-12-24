package apispec

import (
	"math/rand"
	"slices"
	"testing"
)

// Overloads share a QualName. Their order decides the names the generators
// give them (New, New2, ...), so it must not depend on where they, or
// unrelated methods, stood in the input.
func TestSortSpec_OverloadOrderIsIndependentOfInputOrder(t *testing.T) {
	typ := func(qual string) TypeRef { return TypeRef{Name: qual, QualType: qual} }
	ctor := func(params ...string) Function {
		f := Function{Name: "Table", QualName: "lib::Table::Table", IsConstructor: true}
		for _, p := range params {
			f.Params = append(f.Params, Param{Type: typ(p)})
		}
		return f
	}
	get := func(isConst bool) Function {
		return Function{Name: "get", QualName: "lib::Table::get", ReturnType: typ("int"), IsConst: isConst}
	}
	methods := []Function{
		ctor("std::string", "const lib::Type *", "int64_t"),
		ctor(),
		ctor("std::string", "int64_t"),
		ctor("const lib::Options &"),
		get(true),
		get(false),
	}
	// Unrelated methods, enough of them that an unstable sort moves equal
	// elements around.
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n"} {
		methods = append(methods, Function{Name: name, QualName: "lib::Table::" + name})
	}

	signature := func(f Function) string {
		s := f.QualName + "("
		for _, p := range f.Params {
			s += p.Type.QualType + ","
		}
		s += ")"
		if f.IsConst {
			s += " const"
		}
		return s
	}
	order := func(ms []Function) []string {
		spec := &APISpec{Classes: []Class{{Name: "Table", QualName: "lib::Table", Methods: slices.Clone(ms)}}}
		SortSpec(spec)
		var out []string
		for _, m := range spec.Classes[0].Methods {
			if m.Name == "Table" || m.Name == "get" {
				out = append(out, signature(m))
			}
		}
		return out
	}

	want := []string{
		// Fewest parameters first, then by parameter types.
		"lib::Table::Table()",
		"lib::Table::Table(const lib::Options &,)",
		"lib::Table::Table(std::string,int64_t,)",
		"lib::Table::Table(std::string,const lib::Type *,int64_t,)",
		// Same parameters and return type: the non-const overload first.
		"lib::Table::get()",
		"lib::Table::get() const",
	}
	if got := order(methods); !slices.Equal(got, want) {
		t.Fatalf("overload order:\n got  %q\n want %q", got, want)
	}

	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 200; i++ {
		shuffled := slices.Clone(methods)
		rng.Shuffle(len(shuffled), func(a, b int) { shuffled[a], shuffled[b] = shuffled[b], shuffled[a] })
		// Removing one unrelated method must not move the overloads either.
		if i%2 == 1 {
			for k, m := range shuffled {
				if m.Name == "h" {
					shuffled = slices.Delete(shuffled, k, k+1)
					break
				}
			}
		}
		if got := order(shuffled); !slices.Equal(got, want) {
			t.Fatalf("input permutation %d changed the overload order:\n got  %q\n want %q", i, got, want)
		}
	}
}

// Enum aliases share a value; their order must not depend on the input.
func TestSortSpec_EnumAliasOrderIsIndependentOfInputOrder(t *testing.T) {
	values := []EnumValue{{Name: "B", Value: 1}, {Name: "A", Value: 1}, {Name: "Z", Value: 0}, {Name: "C", Value: 1}}
	for _, name := range []string{"d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o"} {
		values = append(values, EnumValue{Name: name, Value: 1})
	}
	names := func(vs []EnumValue) []string {
		spec := &APISpec{Enums: []Enum{{Name: "E", QualName: "lib::E", Values: slices.Clone(vs)}}}
		SortSpec(spec)
		var out []string
		for _, v := range spec.Enums[0].Values {
			out = append(out, v.Name)
		}
		return out
	}
	want := names(values)
	if want[0] != "Z" || want[1] != "A" || want[2] != "B" || want[3] != "C" {
		t.Fatalf("enum value order = %q, want Z then aliases by name", want)
	}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 100; i++ {
		shuffled := slices.Clone(values)
		rng.Shuffle(len(shuffled), func(a, b int) { shuffled[a], shuffled[b] = shuffled[b], shuffled[a] })
		if got := names(shuffled); !slices.Equal(got, want) {
			t.Fatalf("input permutation %d changed the alias order:\n got  %q\n want %q", i, got, want)
		}
	}
}
