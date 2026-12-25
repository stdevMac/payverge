"use client";

import React from "react";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import {
  Button,
  Input,
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
} from "@nextui-org/react";
// L3-25: single source for the name cap — the same constant backs the BE
// binding tag, so the input must not carry its own literal.
import { MAX_TABLE_SEATS, TABLE_NAME_MAX_LENGTH } from "./tableNameLimits";
import { btnPrimaryNextUI } from "@/components/ui/buttonStyles";
import { useBackToClose } from "./modals/useBackToClose";
import DuplicateNameHint from "./tables/DuplicateNameHint";
import NumberStepper from "./tables/NumberStepper";

// Create-only modal. Table editing (rename / capacity / activate / delete)
// lives in the drawer's Settings + Detail tabs — the old Edit modal here was
// retired and rendered permanently closed, so it was removed along with its
// no-op props.
interface TableModalsProps {
  isCreateOpen: boolean;
  onCreateOpenChange: () => void;
  tableName: string;
  setTableName: (name: string) => void;
  tableCapacity: number;
  setTableCapacity: (capacity: number) => void;
  handleCreateTable: () => void;
  /** Names already in use, to warn about a repeated one. */
  existingNames?: readonly string[];
  /** True while the create request is in flight (guards double-submit). */
  isCreating?: boolean;
}

export default function TableModals({
  isCreateOpen,
  onCreateOpenChange,
  tableName,
  setTableName,
  tableCapacity,
  setTableCapacity,
  handleCreateTable,
  existingNames = [],
  isCreating = false,
}: TableModalsProps) {
  // Translation setup
  const { locale } = useSimpleLocale();
  const [currentLocale, setCurrentLocale] = React.useState(locale);

  // Update translations when locale changes
  React.useEffect(() => {
    setCurrentLocale(locale);
  }, [locale]);

  // Translation helper
  const tString = (
    key: string,
    params?: Record<string, string | number>,
  ): string => {
    const fullKey = `businessDashboard.dashboard.tableManager.${key}`;
    const result = getTranslation(fullKey, currentLocale, params);
    return Array.isArray(result) ? result[0] || key : (result as string);
  };

  useBackToClose(isCreateOpen, () => {
    if (!isCreating) onCreateOpenChange();
  });

  const nameRef = React.useRef<HTMLInputElement>(null);
  const [nameMissing, setNameMissing] = React.useState(false);

  React.useEffect(() => {
    if (!isCreateOpen) return;
    setNameMissing(false);
    // Typing replaces the suggested name and Enter adds the table. On a touch
    // screen this would only open the keyboard over the dialog.
    if (!window.matchMedia?.("(hover: hover) and (pointer: fine)").matches) return;
    nameRef.current?.focus();
    nameRef.current?.select();
  }, [isCreateOpen]);

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (isCreating) return;
    if (!tableName.trim()) {
      setNameMissing(true);
      nameRef.current?.focus();
      return;
    }
    handleCreateTable();
  };

  const changeName = (name: string) => {
    setTableName(name);
    setNameMissing(false);
  };

  return (
    <Modal
      scrollBehavior="inside"
      isOpen={isCreateOpen}
      onOpenChange={onCreateOpenChange}
    >
      <ModalContent>
        {(onClose) => (
          <form
            onSubmit={handleSubmit}
            noValidate
            className="flex min-h-0 flex-1 flex-col"
          >
            <ModalHeader>{tString("modals.create.title")}</ModalHeader>
            <ModalBody>
              <Input
                ref={nameRef}
                label={tString("modals.create.tableName")}
                placeholder={tString("modals.create.placeholder")}
                value={tableName}
                onValueChange={changeName}
                isRequired
                isInvalid={nameMissing}
                errorMessage={tString("modals.create.nameRequired")}
                maxLength={TABLE_NAME_MAX_LENGTH}
                description={`${tableName.length}/${TABLE_NAME_MAX_LENGTH}`}
                data-testid="create-table-name"
              />
              <DuplicateNameHint
                name={tableName}
                otherNames={existingNames}
                onUse={changeName}
                t={tString}
              />
              <div className="space-y-2">
                <label
                  htmlFor="create-table-seats"
                  className="block text-sm font-medium text-ink-900"
                >
                  {tString("modals.create.capacity")}
                </label>
                <NumberStepper
                  id="create-table-seats"
                  value={tableCapacity}
                  onChange={setTableCapacity}
                  max={MAX_TABLE_SEATS}
                  label={tString("modals.create.capacity")}
                  decreaseLabel={tString("detailModal.decreaseSeats")}
                  increaseLabel={tString("detailModal.increaseSeats")}
                />
              </div>
            </ModalBody>
            <ModalFooter>
              <Button
                variant="light"
                radius="full"
                onPress={onClose}
                isDisabled={isCreating}
              >
                {tString("modals.create.cancel")}
              </Button>
              <Button
                type="submit"
                radius="full"
                className={btnPrimaryNextUI}
                isLoading={isCreating}
                isDisabled={isCreating}
              >
                {tString("modals.create.create")}
              </Button>
            </ModalFooter>
          </form>
        )}
      </ModalContent>
    </Modal>
  );
}
