package emails

import (
	"strings"
	"testing"
)

func TestGenericNotificationIsSignedByTheInstance(t *testing.T) {
	t.Setenv("PRODUCT_NAME", "Bistro Cloud")
	t.Setenv("LOGO_URL", "/logo.png")
	tm, err := NewTemplateManager(realTemplatesRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"en", "es", "es_ar"} {
		data := map[string]interface{}{"title": "T", "message": "M"}
		addInstanceTemplateFields(data)
		body, err := tm.Render(lang, "generic_notification", data)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(body, "Payverge") || strings.Count(body, "Bistro Cloud") < 2 {
			t.Errorf("%s: want the instance name and not Payverge:\n%s", lang, body)
		}
	}
}
