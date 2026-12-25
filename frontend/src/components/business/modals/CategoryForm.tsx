"use client";

import React, { useEffect, useState } from "react";
import {
  Input,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
  Textarea,
} from "@nextui-org/react";
import { btnPrimary } from "@/components/ui/buttonStyles";
import CategoryChips from "../MenuBuilder/components/CategoryChips";
import { isNameTaken } from "./moneyField";
import { useChangedSinceOpen, useDiscardGuard } from "./useDiscardGuard";

export interface CategoryFormProps {
  isOpen: boolean;
  onOpenChange: () => void;
  categoryName: string;
  setCategoryName: (name: string) => void;
  categoryDescription: string;
  setCategoryDescription: (description: string) => void;
  isSaving?: boolean;
  onResetForm: () => void;
  /** The other categories of the menu, to point out a name that is taken. */
  otherCategories?: { name: string }[];
  tString: (key: string, params?: Record<string, string | number>) => string;
}

interface CategoryDialogProps extends CategoryFormProps {
  id: string;
  title: string;
  submitLabel: string;
  discardTitle: string;
  discardBody: string;
  suggestNames?: boolean;
  onSubmit: () => void;
}

/** The add and edit category dialogs, which differ only in their words. */
export default function CategoryForm({
  id,
  title,
  submitLabel,
  discardTitle,
  discardBody,
  suggestNames = false,
  onSubmit,
  isOpen,
  onOpenChange,
  categoryName,
  setCategoryName,
  categoryDescription,
  setCategoryDescription,
  isSaving = false,
  onResetForm,
  otherCategories,
  tString,
}: CategoryDialogProps) {
  const isDirty = useChangedSinceOpen(isOpen, [categoryName, categoryDescription]);
  const { requestClose, prompt } = useDiscardGuard({
    isOpen,
    isDirty,
    isSaving,
    onClose: () => {
      onResetForm();
      onOpenChange();
    },
    title: discardTitle,
    description: discardBody,
    keepLabel: tString("discard.keep"),
    discardLabel: tString("discard.confirm"),
  });
  const [showMissing, setShowMissing] = useState(false);
  useEffect(() => setShowMissing(false), [isOpen]);
  const nameMissing = !categoryName.trim();
  const nameId = `${id}-name`;

  return (
    <>
      <Modal
        isOpen={isOpen}
        onOpenChange={(next) => {
          if (next === false) requestClose();
        }}
        size="md"
      >
        <ModalContent>
          {() => (
            <>
              <ModalHeader className="text-lg font-semibold text-ink-900">
                {title}
              </ModalHeader>
              <ModalBody>
                <form
                  id={id}
                  noValidate
                  className="space-y-4"
                  onSubmit={(event) => {
                    event.preventDefault();
                    if (isSaving) return;
                    if (nameMissing) {
                      setShowMissing(true);
                      document.getElementById(nameId)?.focus();
                      return;
                    }
                    onSubmit();
                  }}
                >
                  <Input
                    id={nameId}
                    label={tString("categories.categoryName")}
                    placeholder={tString("categories.categoryNamePlaceholder")}
                    value={categoryName}
                    onValueChange={setCategoryName}
                    isRequired
                    autoFocus
                    isInvalid={showMissing && nameMissing}
                    errorMessage={
                      showMissing && nameMissing
                        ? tString("validation.nameRequired")
                        : undefined
                    }
                    description={
                      isNameTaken(categoryName, otherCategories)
                        ? tString("categories.duplicateName")
                        : undefined
                    }
                    variant="bordered"
                  />
                  {suggestNames && nameMissing ? (
                    <CategoryChips
                      tString={tString}
                      taken={otherCategories}
                      onPick={(name) => {
                        setCategoryName(name);
                        document.getElementById(nameId)?.focus();
                      }}
                    />
                  ) : null}
                  <Textarea
                    label={tString("categories.categoryDescription")}
                    placeholder={tString(
                      "categories.categoryDescriptionPlaceholder",
                    )}
                    value={categoryDescription}
                    onValueChange={setCategoryDescription}
                    minRows={2}
                    variant="bordered"
                  />
                </form>
              </ModalBody>
              <ModalFooter className="gap-2">
                <button
                  type="button"
                  onClick={requestClose}
                  className="min-h-11 rounded-full px-4 py-2 text-sm font-medium text-ink-600 transition-colors hover:bg-warm-100 hover:text-ink-950 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand [@media(hover:hover)_and_(pointer:fine)]:min-h-0"
                >
                  {tString("buttons.cancel")}
                </button>
                <button
                  type="submit"
                  form={id}
                  disabled={isSaving}
                  aria-busy={isSaving}
                  className={btnPrimary}
                >
                  {isSaving ? tString("buttons.saving") : submitLabel}
                </button>
              </ModalFooter>
            </>
          )}
        </ModalContent>
      </Modal>
      {prompt}
    </>
  );
}
