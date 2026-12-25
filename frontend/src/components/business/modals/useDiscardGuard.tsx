"use client";

import React, { useEffect, useState } from "react";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";
import ConfirmationModal from "./ConfirmationModal";
import { useBackToClose } from "./useBackToClose";

interface DiscardGuardOptions {
  isOpen: boolean;
  /** Something was typed or changed since the dialog opened. */
  isDirty: boolean;
  /** A save under way decides itself whether the form closes. */
  isSaving?: boolean;
  onClose: () => void;
  /** The question; by default a plain "Discard your changes?". */
  title?: string;
  description?: string;
  keepLabel?: string;
  discardLabel?: string;
}

/**
 * One way out of a form dialog. Pass `requestClose` to every exit (outside
 * tap, X, Escape, Cancel); Back is handled here. An untouched form closes at
 * once, otherwise the prompt asks first.
 */
export function useDiscardGuard({
  isOpen,
  isDirty,
  isSaving = false,
  onClose,
  title,
  description,
  keepLabel,
  discardLabel,
}: DiscardGuardOptions): { requestClose: () => void; prompt: React.ReactNode } {
  const { locale } = useSimpleLocale();
  const text = (key: string) =>
    getTranslation(
      `businessDashboard.dashboard.menuBuilder.discard.${key}`,
      locale,
    ) as string;
  const [isAsking, setIsAsking] = useState(false);
  // A save can finish, and close the dialog, under the question.
  useEffect(() => {
    if (!isOpen || !isDirty) setIsAsking(false);
  }, [isOpen, isDirty]);

  const requestClose = () => {
    if (isSaving) return;
    if (isDirty) setIsAsking(true);
    else onClose();
  };
  useBackToClose(isOpen, requestClose);

  return {
    requestClose,
    prompt: (
      <ConfirmationModal
        isOpen={isOpen && isDirty && isAsking}
        onOpenChange={() => setIsAsking(false)}
        title={title ?? text("changes")}
        description={description ?? text("typedLost")}
        cancelLabel={keepLabel ?? text("keep")}
        confirmLabel={discardLabel ?? text("confirm")}
        onConfirm={onClose}
        isDanger
      />
    ),
  };
}

/** True when `values` differ from what they were when the dialog opened. */
export function useChangedSinceOpen(isOpen: boolean, values: unknown): boolean {
  const current = JSON.stringify(values);
  const [opened, setOpened] = useState(isOpen ? current : null);
  if (isOpen && opened === null) setOpened(current);
  if (!isOpen && opened !== null) setOpened(null);
  return isOpen && opened !== null && current !== opened;
}
