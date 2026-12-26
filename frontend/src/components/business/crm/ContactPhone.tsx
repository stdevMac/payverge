"use client";

import React, { useState } from "react";
import { Button, Input } from "@nextui-org/react";
import { businessCRMAPI, type CustomerBusiness } from "@/api/crm";
import { runWithFeedback } from "@/lib/runWithFeedback";

interface ContactPhoneProps {
  businessId: number;
  customer: CustomerBusiness;
  canWrite: boolean;
  t: (key: string) => string;
  onSaved: (phone: string) => void;
}

/**
 * The number the venue has for a guest. It is the venue's own note: a number
 * from the guest's account shows beside it, only when they share it.
 */
export function ContactPhone({
  businessId,
  customer,
  canWrite,
  t,
  onSaved,
}: ContactPhoneProps) {
  const own = customer.contact_phone ?? "";
  const shared = customer.customer?.phone ?? "";
  const [draft, setDraft] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const save = async () => {
    const phone = (draft ?? "").trim();
    const result = await runWithFeedback(
      () =>
        businessCRMAPI.updateCustomerContactPhone(
          businessId,
          customer.id,
          phone,
        ),
      {
        success: t("toasts.phoneSaved"),
        error: t("toasts.phoneError"),
        setBusy: setSaving,
      },
    );
    if (result === undefined) return;
    setDraft(null);
    onSaved(phone);
  };

  if (!own && !shared && !canWrite) return null;

  return (
    <div data-testid="crm-contact-phone">
      <p className="text-sm text-ink-600">{t("phone")}</p>
      {draft === null ? (
        <>
          {own || shared ? (
            <p className="font-medium">{own || shared}</p>
          ) : null}
          {own && shared && own !== shared ? (
            <p className="text-sm text-ink-600">
              {t("phoneFromGuest").replace("{phone}", () => shared)}
            </p>
          ) : null}
          {canWrite ? (
            <Button
              size="sm"
              variant="light"
              className="-ml-3 text-brand"
              onPress={() => setDraft(own)}
            >
              {t(own ? "editPhone" : "addPhone")}
            </Button>
          ) : null}
        </>
      ) : (
        <div className="mt-1 space-y-2">
          <Input
            size="sm"
            type="tel"
            aria-label={t("phone")}
            maxLength={50}
            value={draft}
            onValueChange={setDraft}
            isDisabled={saving}
          />
          <div className="flex gap-2">
            <Button
              size="sm"
              className="bg-brand text-white hover:bg-brand-dark"
              isLoading={saving}
              onPress={() => void save()}
            >
              {t("save")}
            </Button>
            <Button
              size="sm"
              variant="light"
              isDisabled={saving}
              onPress={() => setDraft(null)}
            >
              {t("cancel")}
            </Button>
          </div>
        </div>
      )}
    </div>
  );
}
