"use client";

import { useEffect, useState } from "react";
import { SelectItem } from "@nextui-org/react";

import { fetchPrintLanguage, updatePrintLanguage } from "@/api/print";
import type { PrintLanguage } from "@/api/print";
import { LabelledSelect } from "@/components/ui/LabelledSelect";

/** Names stay in their own language, as in every language list. */
const LANGUAGES: { key: PrintLanguage; label: string }[] = [
  { key: "en", label: "English" },
  { key: "es", label: "Español" },
  { key: "es-AR", label: "Español (Argentina)" },
];

interface Props {
  businessId: number;
  canWrite: boolean;
  t: (key: string) => string;
  onError: (error: unknown) => void;
}

/** The language of the receipts and kitchen tickets that print on their own. */
export default function PrintLanguageSetting({
  businessId,
  canWrite,
  t,
  onError,
}: Props) {
  const [language, setLanguage] = useState<PrintLanguage | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let stale = false;
    const load = async () => {
      try {
        const { print_language } = await fetchPrintLanguage(businessId);
        if (!stale) setLanguage(print_language);
      } catch {
        // The printers still work; the setting stays hidden until a reload.
      }
    };
    void load();
    return () => {
      stale = true;
    };
  }, [businessId]);

  if (language === null) return null;

  const choose = async (next: PrintLanguage) => {
    setSaving(true);
    try {
      const saved = await updatePrintLanguage(businessId, next);
      setLanguage(saved.print_language);
    } catch (error) {
      onError(error);
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="max-w-md">
      <LabelledSelect
        label={t("printLanguage.label")}
        description={t("printLanguage.hint")}
        selectedKeys={[language]}
        isDisabled={!canWrite || saving}
        disallowEmptySelection
        onSelectionChange={(keys) => {
          const next = Array.from(keys)[0] as PrintLanguage | undefined;
          if (next && next !== language) void choose(next);
        }}
        data-testid="print-language"
      >
        {LANGUAGES.map((option) => (
          <SelectItem key={option.key} textValue={option.label}>
            {option.label}
          </SelectItem>
        ))}
      </LabelledSelect>
    </div>
  );
}
