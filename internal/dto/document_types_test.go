package dto

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// chk_property_documents_type (migration 000018) is what actually rejects an
// unknown document_type, and it lives in SQL where the compiler cannot see it.
// The admin allowlist already drifted once: it offered six types the constraint
// rejects, so each correctly formed request failed the insert as a 500. Comparing
// both upload DTOs with the migration itself, instead of with a hand-copied list,
// is the only version of this check that notices the next drift.
const documentsMigration = "../database/migrations/000018_create_property_documents.up.sql"

var quotedType = regexp.MustCompile(`'([a-z_]+)'`)

func TestUploadDocumentTypeAllowlistsMatchMigration(t *testing.T) {
	allowed := migrationDocumentTypes(t)

	for _, upload := range []struct {
		name string
		body any
	}{
		{name: "admin", body: UploadDocumentRequest{}},
		{name: "developer", body: DeveloperUploadDocumentRequest{}},
	} {
		if got := bindingOneOf(t, upload.body); !slices.Equal(allowed, got) {
			t.Errorf("%s document_type allowlist has drifted from chk_property_documents_type:\n\tdatabase: %v\n\trequest:  %v",
				upload.name, allowed, got)
		}
	}
}

// migrationDocumentTypes reads the values inside the constraint's IN (...) list.
func migrationDocumentTypes(t *testing.T) []string {
	t.Helper()

	raw, err := os.ReadFile(documentsMigration)
	if err != nil {
		t.Fatalf("read %s: %v", documentsMigration, err)
	}

	sql := string(raw)
	at := strings.Index(sql, "chk_property_documents_type")
	if at < 0 {
		t.Fatalf("%s no longer defines chk_property_documents_type", documentsMigration)
	}
	in := strings.Index(sql[at:], "IN (")
	if in < 0 {
		t.Fatalf("chk_property_documents_type no longer has an IN (...) list")
	}
	list := sql[at+in:]
	if end := strings.Index(list, ")"); end >= 0 {
		list = list[:end]
	}

	matches := quotedType.FindAllStringSubmatch(list, -1)
	if len(matches) == 0 {
		t.Fatal("chk_property_documents_type lists no document types")
	}
	types := make([]string, 0, len(matches))
	for _, match := range matches {
		types = append(types, match[1])
	}
	sort.Strings(types)
	return types
}

// bindingOneOf returns the sorted values of a struct's document_type oneof rule.
func bindingOneOf(t *testing.T, body any) []string {
	t.Helper()

	field, ok := reflect.TypeOf(body).FieldByName("DocumentType")
	if !ok {
		t.Fatalf("%T has no DocumentType field", body)
	}
	for _, rule := range strings.Split(field.Tag.Get("binding"), ",") {
		values, ok := strings.CutPrefix(rule, "oneof=")
		if !ok {
			continue
		}
		list := strings.Fields(values)
		sort.Strings(list)
		return list
	}
	t.Fatalf("%T has no oneof rule on document_type", body)
	return nil
}
