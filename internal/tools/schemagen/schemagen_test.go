package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestTSModuleImportsGenericsAndDeterministicOutput(t *testing.T) {
	child, err := parseTS(`
import type { pb, uint_32 } from '@snowluma/proton';
export interface Child { value?: pb<1, uint_32>; }
`, "dir/child.ts")
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := parseTS(`export interface Child {}`, "other/child.ts")
	if err != nil {
		t.Fatal(err)
	}
	parent, err := parseTS(`
import type { pb, pb_optional, pb_repeated, int_32, uint_32 } from '@snowluma/proton';
import type {
    Child as Renamed,
} from './child';
export interface Parent<T = Renamed> {
    child?: pb<0x10, Renamed>;
    generic?: pb<2, T>;
    legacy?: pb<3, int_32>;
    optionalLegacy?: pb_optional<4, int_32>;
    repeatedLegacy?: pb_repeated<5, int_32>;
}
export interface Empty {}
`, "dir/parent.ts")
	if err != nil {
		t.Fatal(err)
	}
	all := append(append(parent, child...), duplicate...)
	files, err := render(all)
	if err != nil {
		t.Fatal(err)
	}
	again, err := render(all)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(files, again) {
		t.Fatal("render is not deterministic")
	}
	got := string(files["proton/dir_parent_ts.go"])
	for _, want := range []string{
		"func DirParentParentSchema(t *wire.Schema) *wire.Schema",
		"return DirChildChildSchema",
		"return t",
		"DirParentEmptySchema = wire.NewSchema",
		"wire.FL(\"legacy\", 3)",
		"wire.OL(\"optionalLegacy\", 4)",
		"wire.RL(\"repeatedLegacy\", 5)",
		"func init()",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated parent does not contain %q:\n%s", want, got)
		}
	}
}

func TestKotlinNestedQualifiedReferencesAndAnnotations(t *testing.T) {
	elem, err := parseKT(`
package org.ntqqrev.acidify.internal.proto.message
import kotlinx.serialization.Serializable
@Serializable internal class Elem()
`, "message/Elem.kt")
	if err != nil {
		t.Fatal(err)
	}
	nested, err := parseKT(`
package org.ntqqrev.acidify.internal.proto.message.media
import kotlinx.serialization.Serializable
import kotlinx.serialization.protobuf.ProtoNumber
import kotlinx.serialization.protobuf.ProtoPacked
import kotlinx.serialization.protobuf.ProtoType
import kotlinx.serialization.protobuf.ProtoIntegerType
import org.ntqqrev.acidify.internal.proto.message.Elem

@Serializable
internal class Outer(
    @ProtoNumber(0x501) val body: Body = Body(),
    @ProtoNumber(2) @ProtoType(ProtoIntegerType.FIXED) val ip: Int = 0,
    @ProtoNumber(3) @ProtoPacked val ids: List<Int> = emptyList(),
    @ProtoNumber(4) val props: Map<String, Int> = emptyMap(),
    @ProtoNumber(5) val text: String = "a,b{}",
    @ProtoNumber(6) val elem: Elem = Elem(),
    @ProtoNumber(7) val empty: ByteArray = byteArrayOf(),
) {
    @Serializable
    internal class Body(
        @ProtoNumber(1) val sibling: Sibling = Sibling(),
    )
    @Serializable
    internal class Sibling(
        @ProtoNumber(1) val value: Int = 0,
    )
}

@Serializable
internal class Other(
    @ProtoNumber(1) val body: Outer.Body = Outer.Body(),
)

internal class Wrapper {
    @Serializable
    internal class Nested()
}
`, "message/media/nested.kt")
	if err != nil {
		t.Fatal(err)
	}
	if len(nested) != 5 {
		t.Fatalf("got %d messages, want Outer/Body/Sibling/Other/Wrapper_Nested: %#v", len(nested), nested)
	}
	files, err := render(append(nested, elem...))
	if err != nil {
		t.Fatal(err)
	}
	got := string(files["acidify/message_media_nested_kt.go"])
	for _, want := range []string{
		"MessageMediaOuterBodySchema",
		"MessageMediaOtherSchema",
		"MessageMediaWrapperNestedSchema",
		"MessageMediaOuterPropsEntrySchema",
		"wire.RP(\"ids\", 3, wire.Int32)",
		"wire.F(\"ip\", 2, wire.Fixed32)",
		"wire.ON(\"empty\", 7)",
		"return MessageElemSchema",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("generated Kotlin does not contain %q:\n%s", want, got)
		}
	}
}

func TestUnsupportedDeclarationsAndReferencesFail(t *testing.T) {
	if _, err := parseKT(`
import kotlinx.serialization.Serializable
@Serializable class Broken(val value: Int)
`, "broken.kt"); err == nil {
		t.Fatal("accepted a constructor property without @ProtoNumber")
	}
	messages, err := parseTS(`export interface Broken { value?: pb<1, Missing>; }`, "broken.ts")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := render(messages); err == nil || !strings.Contains(err.Error(), "unknown Proton message") {
		t.Fatalf("unknown reference was not reported: %v", err)
	}
}
