"use client";

import React, { useState } from "react";
import { QrCode } from "lucide-react";
import { Button } from "@nextui-org/react";
import ActivationPanel from "../shared/ActivationPanel";
import { btnPrimaryNextUI } from "@/components/ui/buttonStyles";
import NumberStepper from "./NumberStepper";

/** The server takes at most this many names in one request. */
const MAX_TABLES = 100;
const DEFAULT_TABLES = 10;

interface TablesQuickStartProps {
  /** Omitted when the role cannot add tables. Rejects when nothing was made. */
  onCreate?: (names: string[]) => Promise<void>;
  t: (key: string, params?: Record<string, string | number>) => string;
}

/** The empty Tables tab: one question, one button. */
export default function TablesQuickStart({ onCreate, t }: TablesQuickStartProps) {
  const [count, setCount] = useState(DEFAULT_TABLES);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);

  if (!onCreate) {
    return (
      <ActivationPanel
        icon={QrCode}
        title={t("emptyState.readOnlyTitle")}
        description={t("emptyState.readOnlyBody")}
        action={null}
      />
    );
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setFailed(false);
    try {
      await onCreate(
        Array.from({ length: count }, (_, i) => t("newTableName", { n: i + 1 })),
      );
    } catch {
      setFailed(true);
      setBusy(false);
    }
  };

  return (
    <ActivationPanel
      icon={QrCode}
      title={t("emptyState.title")}
      description={t("emptyState.description")}
      action={
        <form
          onSubmit={submit}
          noValidate
          className="flex flex-col items-center gap-5"
        >
          <NumberStepper
            id="table-count"
            value={count}
            onChange={setCount}
            max={MAX_TABLES}
            label={t("emptyState.countLabel")}
            decreaseLabel={t("emptyState.decrease")}
            increaseLabel={t("emptyState.increase")}
          />
          <Button
            type="submit"
            radius="full"
            size="lg"
            isLoading={busy}
            className={btnPrimaryNextUI}
          >
            {t(count === 1 ? "emptyState.create_one" : "emptyState.create_other", {
              count,
            })}
          </Button>
          {failed ? (
            <p role="alert" className="max-w-sm text-sm text-rose-700">
              {t("emptyState.createFailed")}
            </p>
          ) : null}
        </form>
      }
    />
  );
}
