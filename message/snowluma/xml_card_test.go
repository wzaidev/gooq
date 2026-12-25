package snowluma

import (
	"reflect"
	"testing"

	"github.com/wzaidev/gooq/wire"
)

func TestReadXMLMsgAttributesPortedSourceCases(t *testing.T) {
	xml := "\uFEFF <?xml version=\"1.0\"?> <!-- header --> <?card data?>" +
		"<msg brief=\"a > b\" serviceID = '&#51;&#x35;' " +
		"m_resid = \"res&amp;&lt;&gt;&quot;&apos;&amp;lt;\" " +
		"m_fileName = 'key&#9;&#xA;&#13;&#x1F642;' />"
	attributes, ok := ReadXMLMsgAttributes(xml)
	if !ok {
		t.Fatal("valid root declaration rejected")
	}
	want := map[string]string{
		"brief": "a > b", "serviceID": "35", "m_resid": "res&<>\"'&lt;", "m_fileName": "key\t\n\r🙂",
	}
	if !reflect.DeepEqual(attributes, want) {
		t.Fatalf("attributes = %#v, want %#v", attributes, want)
	}
}

func TestReadXMLMsgAttributesNeverBorrowsNonRootAttributes(t *testing.T) {
	cases := []string{
		`<msg><title>serviceID="35" m_resid="fake"</title></msg>`,
		`<msg><!-- serviceID="35" m_resid="fake" --></msg>`,
		`<msg><child serviceID="35" m_resid="fake" /></msg>`,
		`<msg><![CDATA[<msg serviceID="35" m_resid="fake" />]]></msg>`,
		`<msg brief='serviceID="35" m_resid="fake"' />`,
		`<msg data-serviceID="35" m_resid="fake" />`,
		`<msg serviceID="35" data-m_resid="fake" />`,
		`<msg serviceID="35"><child m_resid="fake" /></msg>`,
	}
	for _, xml := range cases {
		attributes, ok := ReadXMLMsgAttributes(xml)
		if !ok {
			t.Errorf("valid root rejected: %s", xml)
			continue
		}
		if attributes["serviceID"] == "35" && attributes["m_resid"] == "fake" {
			t.Errorf("borrowed non-root declaration: %s", xml)
		}
	}
	for _, xml := range []string{
		`<!-- <msg serviceID="35" m_resid="fake" /> --><msg />`,
		`<?test <msg serviceID="35" m_resid="fake" /> ?><msg />`,
	} {
		attributes, ok := ReadXMLMsgAttributes(xml)
		if !ok || len(attributes) != 0 {
			t.Errorf("real empty root = %#v, %v", attributes, ok)
		}
	}
}

func TestReadXMLMsgAttributesRejectsAmbiguousRoots(t *testing.T) {
	for _, xml := range []string{
		`<wrapper><msg serviceID="35" m_resid="fake" /></wrapper>`,
		`<msg serviceID="35" m_resid="first" m_resid="second" />`,
		`<msg serviceID="35"m_resid="fake" />`,
		`<!-- unterminated <msg serviceID="35" />`,
		`<? unterminated <msg serviceID="35" />`,
	} {
		if attributes, ok := ReadXMLMsgAttributes(xml); ok {
			t.Errorf("ambiguous root accepted as %#v: %s", attributes, xml)
		}
	}
}

func TestReadXMLMsgAttributesRejectsInvalidEntities(t *testing.T) {
	for _, entity := range []string{"&unknown;", "&#0;", "&#xD800;", "&#x110000;", "&amp", "&#X35;"} {
		xml := `<msg serviceID="35" m_resid="res` + entity + `" />`
		if _, ok := ReadXMLMsgAttributes(xml); ok {
			t.Errorf("accepted invalid entity %q", entity)
		}
	}
}

func TestXMLRichMsgForwardAndGenericFallback(t *testing.T) {
	for _, serviceID := range []int32{0, 35} {
		xml := "\uFEFF <?xml version=\"1.0\"?><!-- header --><msg serviceID=\"35\" m_resid=\"res&amp;id\" m_fileName=\"key&#9;\" />"
		body := richBody(wireMessage("richMsg", wire.Message{"serviceId": serviceID, "template1": plainCard(xml)}))
		elements := DecodeRichBody(body, true)
		forward := requireElement[*ForwardElement](t, elements, 0)
		if forward.ResID != "res&id" || forward.ForwardUUID != "key\t" || len(elements) != 1 {
			t.Fatalf("service %d: %#v", serviceID, forward)
		}
	}

	uuidName := "MultiMsg_C125CE25-AE7E-4E1A-ABDC-9750918162EB"
	xml := `<msg serviceID="35" action="viewMultiMsg" m_fileName="` + uuidName + `" />`
	forward := requireElement[*ForwardElement](t, DecodeRichBody(richBody(wireMessage("richMsg", wire.Message{"template1": plainCard(xml)})), true), 0)
	if forward.ResID != uuidName || forward.ForwardUUID != uuidName {
		t.Fatalf("filename forward = %#v", forward)
	}

	malformedRoot := `<msg serviceID="35" m_resid="first" m_resid="second" />`
	generic := requireElement[*XMLElement](t, DecodeRichBody(richBody(wireMessage("richMsg", wire.Message{"template1": plainCard(malformedRoot)})), true), 0)
	if generic.Text != malformedRoot || generic.SubType != 0 {
		t.Fatalf("generic XML = %#v", generic)
	}
}

// wireMessage keeps fixture declarations readable without introducing a
// production convenience that could hide unknown fields.
func wireMessage(name string, value wire.Message) wire.Message {
	return wire.Message{name: value}
}
