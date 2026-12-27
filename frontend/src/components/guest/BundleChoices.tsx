"use client";

import React, { useEffect, useMemo, useRef, useState } from "react";
import {
  Button,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
} from "@nextui-org/react";
import { Check } from "lucide-react";

import { useBackToClose } from "@/components/business/modals/useBackToClose";
import { useSuppressCookieBanner } from "@/contexts/CookieConsentContext";
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";
import {
  bundleExtras,
  type BundleChoice,
  type BundleDish,
} from "@/lib/bundleChoices";
import { missingRequiredOptions } from "@/lib/requiredOptions";

const optionKey = (dish: number, option: number) => `${dish}:${option}`;

/** The options ticked for the dishes of one bundle. */
export function useBundleChoices(dishes: readonly BundleDish[]) {
  const [ticked, setTicked] = useState<ReadonlySet<string>>(new Set());
  const [missing, setMissing] = useState<string[]>([]);
  const fieldsRef = useRef<HTMLDivElement>(null);

  // Another bundle, or none: nothing of the last one may stay ticked.
  useEffect(() => {
    setTicked(new Set());
    setMissing([]);
  }, [dishes]);

  const choices = useMemo(
    () =>
      dishes.map(
        (dish, dishIndex): BundleChoice => ({
          menuItemId: dish.menuItemId,
          name: dish.name,
          options: dish.options
            .filter((_, index) => ticked.has(optionKey(dishIndex, index)))
            .map(({ id, name, price_change }) => ({
              id,
              name,
              price_change: price_change || 0,
            })),
        }),
      ),
    [dishes, ticked],
  );

  const toggle = (key: string) => {
    setMissing([]);
    setTicked((previous) => {
      const next = new Set(previous);
      if (!next.delete(key)) next.add(key);
      return next;
    });
  };

  /** True when every required option is ticked; otherwise it names the rest. */
  const check = (): boolean => {
    const left = dishes.flatMap((dish, dishIndex) =>
      missingRequiredOptions(dish.options, (_option, index) =>
        ticked.has(optionKey(dishIndex, index)),
      ).map((option) => ({ dish, dishIndex, option })),
    );
    setMissing([
      ...new Set(left.map(({ dish, option }) => `${dish.name}: ${option}`)),
    ]);
    if (left.length === 0) return true;
    const { dish, dishIndex, option } = left[0];
    const position = dish.options.findIndex(({ name }) => name === option);
    const field = fieldsRef.current?.querySelector<HTMLElement>(
      `[data-option="${optionKey(dishIndex, position)}"]`,
    );
    field?.focus();
    return false;
  };

  return {
    ticked,
    toggle,
    choices,
    extras: bundleExtras(choices),
    missing,
    check,
    fieldsRef,
  };
}

export function BundleChoiceFields({
  dishes,
  state,
  formatPrice,
}: {
  dishes: readonly BundleDish[];
  state: ReturnType<typeof useBundleChoices>;
  formatPrice: (amount: number) => string;
}) {
  const { t } = useGuestTranslation();
  return (
    <div ref={state.fieldsRef} className="space-y-6">
      {dishes.map((dish, dishIndex) => (
        <fieldset key={dishIndex} className="min-w-0">
          <legend className="mb-3 break-words text-base font-semibold text-ink-900">
            <bdi>{dish.name}</bdi>
            {dish.units > 1 && (
              <bdi className="font-normal text-ink-600">
                {" "}
                {dish.unit}/{dish.units}
              </bdi>
            )}
          </legend>
          <div className="space-y-2">
            {dish.options.map((option, index) => {
              const key = optionKey(dishIndex, index);
              const isTicked = state.ticked.has(key);
              return (
                <button
                  key={key}
                  type="button"
                  data-option={key}
                  aria-pressed={isTicked}
                  onClick={() => state.toggle(key)}
                  className={`flex min-h-11 w-full items-center gap-3 rounded-xl border-2 p-3 text-start ${
                    isTicked
                      ? "border-ink-900 bg-warm-50"
                      : "border-warm-200 hover:border-warm-300"
                  }`}
                >
                  <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
                    <bdi className="min-w-0 break-words font-medium text-ink-900">
                      {option.name}
                    </bdi>
                    {option.is_required && (
                      <span className="rounded-full bg-amber-100 px-2 py-0.5 text-xs font-medium text-amber-900">
                        {t("menu.required")}
                      </span>
                    )}
                    {(option.price_change ?? 0) !== 0 && (
                      <bdi
                        dir="ltr"
                        className="whitespace-nowrap text-sm text-ink-700"
                      >
                        {option.price_change > 0 ? "+" : ""}
                        {formatPrice(option.price_change)}
                      </bdi>
                    )}
                  </span>
                  <span
                    aria-hidden
                    className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full border-2 ${
                      isTicked ? "border-ink-900 bg-ink-900" : "border-warm-300"
                    }`}
                  >
                    {isTicked && <Check className="h-3 w-3 text-white" />}
                  </span>
                </button>
              );
            })}
          </div>
        </fieldset>
      ))}
    </div>
  );
}

/** The chosen options under a bundle in the cart. */
export function BundleChoiceSummary({
  choices,
}: {
  choices: readonly BundleChoice[] | undefined;
}) {
  const chosen = (choices ?? []).filter(({ options }) => options.length > 0);
  if (chosen.length === 0) return null;
  return (
    <ul className="mt-0.5 space-y-0.5 text-xs text-ink-600">
      {chosen.map(({ name, options }, index) => (
        <li key={index} className="break-words">
          <bdi>{name}</bdi>: <bdi>{options.map((o) => o.name).join(", ")}</bdi>
        </li>
      ))}
    </ul>
  );
}

/** Shown next to the button, so it is in view wherever the guest scrolled to. */
export function BundleChoiceError({ missing }: { missing: readonly string[] }) {
  const { t } = useGuestTranslation();
  if (missing.length === 0) return null;
  return (
    <p role="alert" className="text-sm font-medium text-rose-700">
      {t("menu.chooseRequired", { options: missing.join(", ") })}
    </p>
  );
}

const NO_DISHES: readonly BundleDish[] = [];

/** Asks for the options of the dishes in a bundle before it goes in the cart. */
export function BundleChoiceDialog({
  bundle,
  formatPrice,
  onAdd,
  onClose,
}: {
  /** Null while closed. */
  bundle: {
    name: string;
    price: number;
    quantity: number;
    dishes: readonly BundleDish[];
  } | null;
  formatPrice: (amount: number) => string;
  onAdd: (choices: BundleChoice[]) => void;
  onClose: () => void;
}) {
  const { t } = useGuestTranslation();
  // The last bundle stays on screen while the dialog fades out.
  const lastRef = useRef(bundle);
  if (bundle) lastRef.current = bundle;
  const shown = lastRef.current;
  const dishes = shown?.dishes ?? NO_DISHES;
  const state = useBundleChoices(dishes);
  useSuppressCookieBanner(bundle !== null);
  useBackToClose(bundle !== null, onClose);

  return (
    <Modal
      isOpen={bundle !== null}
      onClose={onClose}
      placement="auto"
      scrollBehavior="inside"
      classNames={{
        // As in the cart: with large text on a small phone all of it scrolls.
        base: "max-h-[85vh] overflow-y-auto",
        body: "min-h-32",
        closeButton: "flex h-11 w-11 items-center justify-center",
      }}
    >
      <ModalContent>
        <ModalHeader className="pe-14">
          <h2 dir="auto" className="min-w-0 break-words text-xl font-semibold text-ink-900">
            {shown?.name}
          </h2>
        </ModalHeader>
        <ModalBody tabIndex={0}>
          <BundleChoiceFields
            dishes={dishes}
            state={state}
            formatPrice={formatPrice}
          />
        </ModalBody>
        <ModalFooter className="flex-col gap-3">
          <BundleChoiceError missing={state.missing} />
          <Button
            size="lg"
            className="h-auto min-h-12 w-full whitespace-normal bg-brand py-2 font-medium text-white hover:bg-brand-dark"
            data-testid="add-bundle-choices"
            onPress={() => {
              if (state.check()) onAdd(state.choices);
            }}
          >
            {t("menu.addToCart")} ·{" "}
            {formatPrice(
              ((shown?.price ?? 0) + state.extras) * (shown?.quantity ?? 1),
            )}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}
