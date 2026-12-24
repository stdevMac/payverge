"use client";

import React, { useEffect, useRef, useState } from "react";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Chip,
  Input,
  Textarea,
  Switch,
} from "@nextui-org/react";
import {
  Plus,
  AlertTriangle,
  ChevronDown,
  ListPlus,
  Tag,
} from "lucide-react";
import { MenuCategory, MenuItemOption } from "../../../api/business";
import { formatCurrency as formatCurrencyIntl } from "../../../api/currency";
import MultipleImageUpload from "../MultipleImageUpload";
import { AIImageTools } from "../MenuBuilder/components/AIImageTools";
import type { DailyLimitInfo } from "../MenuBuilder/hooks/useMenuMutations";
import TagSelector from "../TagSelector";
import { tryParseLocaleDecimal } from "@/lib/parseLocaleDecimal";
import { amountForInput } from "@/lib/amountForInput";
import { useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { DecimalInput } from "@/components/ui/DecimalInput";
import { useModalOpenKey } from "@/hooks/useModalOpenKey";
import { btnPrimary, btnSecondary } from "@/components/ui/buttonStyles";
import { PriceSuggestion, currencyMark, isNameTaken } from "./moneyField";
import { useDiscardGuard } from "./useDiscardGuard";

/** Stable ids so remounts cannot break aria-labelledby / htmlFor (#389). */
const ADD_ITEM_FORM_ID = "add-item-form";
const ADD_ITEM_TITLE_ID = "add-item-dialog-title";
const ADD_ITEM_NAME_ID = "add-item-name";
const ADD_ITEM_PRICE_ID = "add-item-price-field";
const ADD_ITEM_DESC_ID = "add-item-description";
const ADD_ITEM_COGS_ID = "add-item-cogs-field";
const ADD_ITEM_OPTION_NAME_ID = "add-item-option-name";
const ADD_ITEM_OPTION_PRICE_ID = "add-item-option-price-field";

interface AddItemModalProps {
  isOpen: boolean;
  onOpenChange: () => void;
  selectedCategoryIndex: number | null;
  menu: MenuCategory[];
  itemName: string;
  setItemName: (name: string) => void;
  itemDescription: string;
  setItemDescription: (description: string) => void;
  itemPrice: string;
  setItemPrice: (price: string) => void;
  itemCogs: string;
  setItemCogs: (cogs: string) => void;
  defaultCurrency: string;
  itemImages: string[];
  setItemImages: (images: string[]) => void;
  itemAvailable: boolean;
  setItemAvailable: (available: boolean) => void;
  businessId: number;
  itemOptions: MenuItemOption[];
  newOptionName: string;
  setNewOptionName: (name: string) => void;
  newOptionPrice: string;
  setNewOptionPrice: (price: string) => void;
  onAddOption: () => void;
  onRemoveOption: (index: number) => void;
  itemAllergens: string[];
  newAllergen: string;
  setNewAllergen: (allergen: string) => void;
  onAddAllergen: (allergen: string) => void;
  onRemoveAllergen: (allergen: string) => void;
  itemDietaryTags: string[];
  newDietaryTag: string;
  setNewDietaryTag: (tag: string) => void;
  onAddDietaryTag: (tag: string) => void;
  onRemoveDietaryTag: (tag: string) => void;
  /** With `addAnother`, the form stays open and empty for the next dish. */
  onAddItem: (addAnother?: boolean) => void;
  /** The last dish saved from this form while it stayed open. */
  lastAdded?: { name: string; count: number } | null;
  onResetForm: () => void;
  tString: (key: string, params?: Record<string, string | number>) => string;
  onGenerateBreakdown?: (name: string, description: string, dietaryTags?: string[]) => Promise<string | null>;
  onGeneratePhoto?: (name: string, description: string, dietaryTags?: string[]) => Promise<string | null>;
  onEnhancePhoto?: (name: string, description: string, imageUrl: string, dietaryTags?: string[]) => Promise<string | null>;
  isGeneratingBreakdown?: boolean;
  isGeneratingPhoto?: boolean;
  isEnhancing?: boolean;
  isSaving?: boolean;
  onUploadStart: () => (url: string | null) => void;
  isUploading?: boolean;
  dailyLimitReached?: DailyLimitInfo | null;
}

export default function AddItemModal({
  isOpen,
  onOpenChange,
  selectedCategoryIndex,
  menu,
  itemName,
  setItemName,
  itemDescription,
  setItemDescription,
  itemPrice,
  setItemPrice,
  itemCogs,
  setItemCogs,
  defaultCurrency,
  itemImages,
  setItemImages,
  itemAvailable,
  setItemAvailable,
  businessId,
  itemOptions,
  newOptionName,
  setNewOptionName,
  newOptionPrice,
  setNewOptionPrice,
  onAddOption,
  onRemoveOption,
  itemAllergens,
  newAllergen: _newAllergen,
  setNewAllergen: _setNewAllergen,
  onAddAllergen,
  onRemoveAllergen: _onRemoveAllergen,
  itemDietaryTags,
  newDietaryTag: _newDietaryTag,
  setNewDietaryTag: _setNewDietaryTag,
  onAddDietaryTag,
  onRemoveDietaryTag: _onRemoveDietaryTag,
  onAddItem,
  lastAdded = null,
  onResetForm,
  tString,
  onGenerateBreakdown,
  onGeneratePhoto,
  onEnhancePhoto,
  isGeneratingBreakdown = false,
  isGeneratingPhoto = false,
  isEnhancing = false,
  isSaving = false,
  onUploadStart,
  isUploading = false,
  dailyLimitReached,
}: AddItemModalProps) {
  const { locale } = useSimpleLocale();
  // An AI photo takes up to a minute; add it to the images as they are then.
  const latestImages = useRef(itemImages);
  latestImages.current = itemImages;
  // L3-2: tryParseLocaleDecimal returns null for garbage ("abc", "USD12.50").
  // parseLocaleDecimal returned 0 for garbage, so priceValid was true and a
  // $0.00 menu item saved.
  const parsedPrice = tryParseLocaleDecimal(itemPrice, {
    currency: defaultCurrency,
  });
  // The server refuses a dish without a price above 0.
  const priceValid = parsedPrice !== null && parsedPrice > 0;
  // A3b: optional COGS — empty is fine; garbage / negative must show an error
  // (same class as NR-1/NR-2 silent-dead-end).
  const parsedCogs = tryParseLocaleDecimal(itemCogs, {
    currency: defaultCurrency,
    allowDecimals: true,
  });
  const cogsInvalid =
    itemCogs.trim() !== "" &&
    (parsedCogs === null || parsedCogs < 0);
  // Same guard for the option add-on price. A raw "-5"/"5,50" string is truthy,
  // so the old `!newOptionPrice` check left the Add button enabled and the
  // handler then silently discarded the option with no feedback. Gate on a
  // finite, non-negative parse instead, and surface inline feedback only once
  // the operator has actually typed something invalid (not on a pristine field).
  const parsedOptionPrice = tryParseLocaleDecimal(newOptionPrice, {
    currency: defaultCurrency,
  });
  const optionPriceValid =
    parsedOptionPrice !== null && parsedOptionPrice >= 0;
  const optionPriceInvalid =
    newOptionPrice.trim() !== "" && !optionPriceValid;
  // Saving takes in a typed add-on that was not added yet, but not half of one.
  const optionUnfinished =
    !newOptionName.trim() !== !newOptionPrice.trim() || optionPriceInvalid;
  const [showUnfinishedOption, setShowUnfinishedOption] = useState(false);
  const optionRowRef = useRef<HTMLParagraphElement>(null);
  useEffect(() => {
    if (!optionUnfinished) setShowUnfinishedOption(false);
    else if (showUnfinishedOption) {
      optionRowRef.current?.scrollIntoView?.({ block: "center" });
    }
  }, [optionUnfinished, showUnfinishedOption]);
  // L3-13: remount the form body on each open so exit-fade cannot resurrect
  // values. Do not key ModalContent — that remount races NextUI header/input
  // ids and leaves the dialog and textboxes unnamed (#389).
  const openKey = useModalOpenKey(isOpen);
  const addItemTitle = tString("items.addItem");

  const isDirty =
    [itemName, itemDescription, itemPrice, itemCogs, newOptionName, newOptionPrice]
      .some((text) => text.trim() !== "") ||
    !itemAvailable ||
    [itemImages, itemOptions, itemAllergens, itemDietaryTags].some(
      (list) => list.length > 0,
    );
  const { requestClose, prompt } = useDiscardGuard({
    isOpen,
    // A photo on its way counts as something to lose.
    isDirty: isDirty || isUploading,
    isSaving,
    onClose: () => {
      onResetForm();
      onOpenChange();
    },
    title: tString("discard.dish"),
    description: tString("discard.typedLost"),
    keepLabel: tString("discard.keep"),
    discardLabel: tString("discard.confirm"),
  });

  const [showMissing, setShowMissing] = useState(false);
  const [detailsOpen, setDetailsOpen] = useState(false);
  const addedCount = lastAdded?.count ?? 0;
  useEffect(() => {
    setShowMissing(false);
    setDetailsOpen(false);
    if (isOpen && addedCount > 0) {
      document.getElementById(ADD_ITEM_NAME_ID)?.focus({ preventScroll: true });
      // Back to the top, where the line says what was just added.
      document
        .getElementById(ADD_ITEM_FORM_ID)
        ?.firstElementChild?.scrollIntoView?.({ block: "center" });
    }
  }, [isOpen, addedCount]);

  const nameMissing = !itemName.trim();
  const priceMissing = itemPrice.trim() === "";
  const priceError = priceMissing
    ? showMissing
      ? tString("validation.priceRequired")
      : undefined
    : priceValid
      ? undefined
      : tString(
          parsedPrice === 0
            ? "validation.priceAboveZero"
            : "validation.invalidPrice",
        );
  const submit = (addAnother: boolean) => {
    if (isSaving || isUploading) return;
    if (nameMissing || !priceValid) {
      setShowMissing(true);
      document
        .getElementById(nameMissing ? ADD_ITEM_NAME_ID : ADD_ITEM_PRICE_ID)
        ?.focus();
      return;
    }
    if (cogsInvalid || optionUnfinished) {
      setDetailsOpen(true);
      if (optionUnfinished) setShowUnfinishedOption(true);
      if (cogsInvalid) {
        // The field can only take focus once its section is open.
        requestAnimationFrame(() =>
          document.getElementById(ADD_ITEM_COGS_ID)?.focus(),
        );
      }
      return;
    }
    onAddItem(addAnother);
  };
  // Enter in the add-on row adds the add-on, not the dish.
  const addOptionOnEnter = (event: React.KeyboardEvent) => {
    if (event.key !== "Enter") return;
    event.preventDefault();
    if (newOptionName.trim() && optionPriceValid) onAddOption();
  };
  const isBusy = isSaving || isUploading;

  return (
    <>
    <Modal
      isOpen={isOpen}
      onOpenChange={(next) => {
        if (next === false) requestClose();
      }}
      size="3xl"
      scrollBehavior="inside"
    >
      <ModalContent
        className="overflow-hidden rounded-3xl border border-warm-200 bg-white shadow-2xl shadow-warm-900/15"
        aria-label={addItemTitle}
      >
        {() => (
          <>
            <ModalHeader
              as="h2"
              className="flex flex-col gap-1 border-b border-warm-200/80 bg-warm-50/70 px-6 py-5 text-lg font-semibold tracking-normal text-ink-950"
            >
              <span className="flex min-w-0 items-center gap-3">
                <span
                  aria-hidden
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-brand/15 bg-brand/10 text-brand-dark shadow-sm shadow-brand/10"
                >
                  <Plus className="h-4 w-4" />
                </span>
                <span className="flex min-w-0 flex-wrap items-center gap-2">
                  <span id={ADD_ITEM_TITLE_ID}>{addItemTitle}</span>
                  {selectedCategoryIndex !== null && (
                    <span
                      aria-hidden
                      className="rounded-full border border-brand/15 bg-brand/10 px-2.5 py-1 text-xs font-semibold text-brand-dark"
                    >
                      {menu[selectedCategoryIndex]?.name}
                    </span>
                  )}
                </span>
              </span>
            </ModalHeader>
            <ModalBody className="gap-5 bg-white px-6 py-5">
              {/* What every dish needs comes first; the rest waits under
                  "More details". */}
              <form
                key={openKey}
                id={ADD_ITEM_FORM_ID}
                noValidate
                className="contents"
                onSubmit={(event) => {
                  event.preventDefault();
                  submit(false);
                }}
              >
              <p role="status" className={lastAdded ? "-mb-2 text-sm text-ink-600" : "sr-only"}>
                {lastAdded ? tString("items.addedNext", { name: lastAdded.name }) : ""}
              </p>
              <div className="grid grid-cols-1 gap-3 md:grid-cols-[minmax(0,1fr)_160px]">
                <Input
                  id={ADD_ITEM_NAME_ID}
                  label={tString("items.itemName")}
                  placeholder={tString("items.itemNamePlaceholder")}
                  value={itemName}
                  onValueChange={setItemName}
                  maxLength={255}
                  isRequired
                  autoFocus
                  isInvalid={showMissing && nameMissing}
                  errorMessage={
                    showMissing && nameMissing
                      ? tString("validation.nameRequired")
                      : undefined
                  }
                  description={
                    selectedCategoryIndex !== null &&
                    isNameTaken(itemName, menu[selectedCategoryIndex]?.items)
                      ? tString("items.duplicateName")
                      : undefined
                  }
                  variant="bordered"
                />
                <div>
                <DecimalInput
                  id={ADD_ITEM_PRICE_ID}
                  label={tString("items.itemPrice")}
                  placeholder={amountForInput(0, defaultCurrency, locale)}
                  value={itemPrice}
                  onValueChange={setItemPrice}
                  // L3-2: string state + tryParse (null for garbage). No
                  // native type=number/step/min English bubbles in es UI.
                  isRequired
                  min={0}
                  currency={defaultCurrency}
                  isInvalid={priceError !== undefined}
                  errorMessage={priceError}
                  variant="bordered"
                  startContent={currencyMark(defaultCurrency)}
                  endContent={
                    <span className="text-xs font-medium text-ink-500">
                      {defaultCurrency}
                    </span>
                  }
                  data-testid="add-item-price"
                />
                <PriceSuggestion
                  value={itemPrice}
                  currency={defaultCurrency}
                  onAccept={setItemPrice}
                  tString={tString}
                />
                </div>
              </div>
              <Textarea
                id={ADD_ITEM_DESC_ID}
                label={tString("items.itemDescription")}
                placeholder={tString("items.itemDescriptionPlaceholder")}
                value={itemDescription}
                onValueChange={setItemDescription}
                minRows={2}
                variant="bordered"
              />
              {/* Photos */}
              <MultipleImageUpload
                images={itemImages}
                onImagesChange={setItemImages}
                onUploadStart={onUploadStart}
                maxImages={5}
                businessId={businessId}
              />

              <details
                open={detailsOpen}
                onToggle={(event) => setDetailsOpen(event.currentTarget.open)}
                className="group/details"
              >
                <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-xl text-sm font-semibold text-ink-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand [&::-webkit-details-marker]:hidden">
                  <ChevronDown
                    aria-hidden
                    className="h-4 w-4 text-ink-500 transition-transform group-open/details:rotate-180 motion-reduce:transition-none"
                  />
                  {tString("items.moreDetails")}
                </summary>
                <div className="space-y-5 pt-3">
              <div className="flex items-center justify-between gap-4 rounded-2xl border border-warm-200/80 bg-warm-50/70 px-3 py-2.5 shadow-sm shadow-warm-900/5">
                <Switch
                  isSelected={itemAvailable}
                  onValueChange={setItemAvailable}
                  color="success"
                  size="sm"
                >
                  <span className="text-sm font-medium text-ink-700">
                    {tString("items.available")}
                  </span>
                </Switch>
              </div>
              <div className="space-y-1.5">
                <DecimalInput
                  id={ADD_ITEM_COGS_ID}
                  label={tString("items.itemCogs") || "Food cost (per plate)"}
                  placeholder={tString("items.itemCogsPlaceholder") || "0.00"}
                  value={itemCogs}
                  onValueChange={setItemCogs}
                  min={0}
                  currency={defaultCurrency}
                  allowDecimals
                  isInvalid={cogsInvalid}
                  errorMessage={
                    cogsInvalid
                      ? tString("validation.invalidPrice")
                      : undefined
                  }
                  variant="bordered"
                  startContent={currencyMark(defaultCurrency)}
                  endContent={
                    <span className="text-xs font-medium text-ink-500">
                      {defaultCurrency}
                    </span>
                  }
                  data-testid="add-item-cogs"
                />
                <p className="text-xs leading-relaxed text-ink-500">
                  {tString("items.itemCogsHint") ||
                    "Optional plate cost used when no Inventory recipe is linked."}
                </p>
              </div>
              {/* AI image tools */}
              {(onGenerateBreakdown || onGeneratePhoto || onEnhancePhoto) && (
                <AIImageTools
                  tString={tString}
                  itemName={itemName}
                  itemDescription={itemDescription}
                  images={itemImages}
                  isGeneratingBreakdown={!!isGeneratingBreakdown}
                  isGeneratingPhoto={!!isGeneratingPhoto}
                  isEnhancing={!!isEnhancing}
                  onBreakdown={async () => {
                    if (!onGenerateBreakdown || itemImages.length >= 5) return;
                    const url = await onGenerateBreakdown(itemName, itemDescription, itemDietaryTags);
                    if (url) setItemImages([...latestImages.current, url]);
                  }}
                  onGenerate={async () => {
                    if (!onGeneratePhoto || itemImages.length >= 5) return;
                    const url = await onGeneratePhoto(itemName, itemDescription, itemDietaryTags);
                    if (url) setItemImages([...latestImages.current, url]);
                  }}
                  onEnhance={async (imageUrl) => {
                    if (!onEnhancePhoto || itemImages.length >= 5) return;
                    const url = await onEnhancePhoto(itemName, itemDescription, imageUrl, itemDietaryTags);
                    if (url) setItemImages([...latestImages.current, url]);
                  }}
                  dailyLimitReached={dailyLimitReached}
                />
              )}

              {/* Options */}
              <section className="space-y-3 rounded-2xl border border-warm-200/80 bg-warm-50/50 p-3 shadow-sm shadow-warm-900/5">
                <header className="flex items-center gap-2">
                  <ListPlus className="w-4 h-4 text-ink-600" aria-hidden />
                  <h4 className="text-sm font-semibold text-ink-950">
                    {tString("items.options")}
                  </h4>
                  {itemOptions.length > 0 && (
                    <span className="text-xs font-medium text-ink-500">
                      · {itemOptions.length}
                    </span>
                  )}
                </header>
                <p className="-mt-1 text-xs text-ink-600">
                  {tString("items.optionsHelp")}
                </p>
                <div className="flex flex-col sm:flex-row gap-2">
                  <Input
                    id={ADD_ITEM_OPTION_NAME_ID}
                    aria-label={tString("items.optionName")}
                    placeholder={tString("items.optionNamePlaceholder")}
                    value={newOptionName}
                    onValueChange={setNewOptionName}
                    onKeyDown={addOptionOnEnter}
                    variant="bordered"
                    size="sm"
                    classNames={{ inputWrapper: "h-11 min-h-11" }}
                  />
                  <DecimalInput
                    id={ADD_ITEM_OPTION_PRICE_ID}
                    aria-label={tString("items.optionPrice")}
                    placeholder={tString("items.optionPricePlaceholder")}
                    value={newOptionPrice}
                    onValueChange={setNewOptionPrice}
                    onKeyDown={addOptionOnEnter}
                    min={0}
                    currency={defaultCurrency}
                    variant="bordered"
                    size="sm"
                    isInvalid={optionPriceInvalid}
                    errorMessage={
                      optionPriceInvalid
                        ? tString("validation.invalidPrice")
                        : undefined
                    }
                    startContent={currencyMark(defaultCurrency)}
                    classNames={{
                      base: "w-full sm:w-32",
                      inputWrapper: "h-11 min-h-11",
                    }}
                    data-testid="add-item-option-price"
                  />
                  <Button
                    type="button"
                    variant="flat"
                    size="sm"
                    onPress={onAddOption}
                    isDisabled={!newOptionName.trim() || !optionPriceValid}
                    className="h-11 self-stretch border border-brand/15 bg-brand/10 px-4 text-sm font-semibold text-brand-dark shadow-sm shadow-brand/10 transition-colors hover:bg-brand/15 sm:self-auto"
                  >
                    {tString("items.addOptionShort")}
                  </Button>
                </div>
                {showUnfinishedOption && (
                  <p
                    ref={optionRowRef}
                    role="alert"
                    className="text-xs font-medium text-rose-700"
                  >
                    {tString("items.optionUnfinished")}
                  </p>
                )}
                {itemOptions.length > 0 && (
                  <div className="flex flex-wrap gap-1.5">
                    {itemOptions.map((option, index) => (
                      <Chip
                        key={`option-${option.name}-${index}`}
                        onClose={() => onRemoveOption(index)}
                        variant="flat"
                        size="sm"
                        className="border border-brand/15 bg-brand/10 font-medium text-brand-dark"
                      >
                        {option.name} +{formatCurrencyIntl(option.price_change || 0, defaultCurrency || "USD")}
                      </Chip>
                    ))}
                  </div>
                )}
              </section>

              {/* Allergens */}
              <section className="space-y-2 rounded-2xl border border-warm-200/80 bg-white p-3 shadow-sm shadow-warm-900/5">
                <header className="flex items-center gap-2">
                  <AlertTriangle className="w-4 h-4 text-amber-500" />
                  <h4 className="text-sm font-semibold text-ink-950">
                    {tString("items.allergens")}
                  </h4>
                  {itemAllergens.length > 0 && (
                    <span className="text-xs font-medium text-ink-500">
                      · {itemAllergens.length}
                    </span>
                  )}
                </header>
                <p className="text-xs text-ink-600">
                  {tString("items.allergensHelp")}
                </p>
                <TagSelector
                  type="allergens"
                  selectedTags={itemAllergens}
                  onToggleTag={onAddAllergen}
                />
              </section>

              {/* Dietary tags */}
              <section className="space-y-2 rounded-2xl border border-warm-200/80 bg-white p-3 shadow-sm shadow-warm-900/5">
                <header className="flex items-center gap-2">
                  <Tag className="w-4 h-4 text-emerald-500" />
                  <h4 className="text-sm font-semibold text-ink-950">
                    {tString("items.dietaryTags")}
                  </h4>
                  {itemDietaryTags.length > 0 && (
                    <span className="text-xs font-medium text-ink-500">
                      · {itemDietaryTags.length}
                    </span>
                  )}
                </header>
                <p className="text-xs text-ink-600">
                  {tString("items.dietaryTagsHelp")}
                </p>
                <TagSelector
                  type="dietary"
                  selectedTags={itemDietaryTags}
                  onToggleTag={onAddDietaryTag}
                />
              </section>
                </div>
              </details>
              </form>
            </ModalBody>
            <ModalFooter className="flex-wrap justify-end gap-2 border-t border-warm-200/80 bg-warm-50/70 px-6 py-4">
              <button
                type="button"
                onClick={requestClose}
                className="min-h-11 rounded-full px-4 py-2 text-sm font-medium text-ink-600 transition-colors hover:bg-white hover:text-ink-950 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand [@media(hover:hover)_and_(pointer:fine)]:min-h-0"
              >
                {tString("buttons.cancel")}
              </button>
              <button
                type="button"
                onClick={() => submit(true)}
                disabled={isBusy}
                className={`${btnSecondary} order-first w-full justify-center disabled:cursor-not-allowed disabled:opacity-50 sm:order-none sm:w-auto`}
              >
                {tString("buttons.saveAndAddAnother")}
              </button>
              <button
                type="submit"
                form={ADD_ITEM_FORM_ID}
                disabled={isBusy}
                aria-busy={isSaving}
                className={`${btnPrimary} flex-1 justify-center sm:flex-none`}
              >
                {isSaving
                  ? tString("buttons.saving")
                  : isUploading
                    ? tString("buttons.uploadingPhoto")
                    : tString("buttons.createItem")}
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
