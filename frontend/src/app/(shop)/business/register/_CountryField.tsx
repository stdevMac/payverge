"use client";

import { useMemo, useState, type Ref } from "react";
import { Autocomplete, AutocompleteItem } from "@nextui-org/react";
import { countryMatches, getAllCountryOptions } from "@/lib/isoCountries";

const LIST_HEIGHT = 220;
const ROW_HEIGHT = 44;

export function CountryField({
  value,
  onChange,
  showMissing,
  isDisabled,
  locale,
  inputRef,
  t,
}: {
  value: string;
  onChange: (code: string) => void;
  /** The form was submitted without a country. */
  showMissing: boolean;
  isDisabled: boolean;
  locale: string;
  inputRef: Ref<HTMLInputElement>;
  t: (key: string) => string;
}) {
  // Not while someone is still typing in the field.
  const [left, setLeft] = useState(false);
  const isInvalid = !value && (showMissing || left);

  const options = useMemo(() => getAllCountryOptions(locale), [locale]);
  // The list marks its first row as the one Enter takes, so the chosen country
  // comes first instead of Afghanistan.
  const items = useMemo(() => {
    const chosen = options.find((option) => option.code === value);
    return chosen
      ? [chosen, ...options.filter((option) => option !== chosen)]
      : options;
  }, [options, value]);
  const codeByName = useMemo(
    () => new Map(options.map((option) => [option.name, option.code])),
    [options],
  );
  const chosenName = items[0]?.code === value ? items[0].name : null;

  return (
    // Tab takes the marked row, which is fine for "Uru" but picked Afghanistan
    // in a field left empty.
    <div
      onKeyDownCapture={(event) => {
        const { target } = event;
        if (
          event.key === "Tab" &&
          target instanceof HTMLInputElement &&
          target.value === ""
        ) {
          event.stopPropagation();
        }
      }}
    >
      <Autocomplete
        ref={inputRef}
        label={t("businessInfo.fields.country.label")}
        placeholder={t("businessInfo.fields.country.placeholder")}
        aria-label={t("businessInfo.fields.country.label")}
        defaultItems={items}
        defaultFilter={(name, typed) =>
          countryMatches({ name, code: codeByName.get(name) ?? "" }, typed)
        }
        selectedKey={value || null}
        onSelectionChange={(key) => onChange((key as string) || "")}
        onFocus={() => setLeft(false)}
        onBlur={() => setLeft(true)}
        // A tap selects the current name, so that typing replaces it. Later taps
        // in a half-typed search place the cursor as usual.
        onClick={(event) => {
          const input = event.target;
          if (input instanceof HTMLInputElement && input.value === chosenName) {
            input.select();
          }
        }}
        // Opening the list can scroll the page. Closing on that scroll put the
        // old country back over what was being typed.
        popoverProps={{ shouldCloseOnScroll: false }}
        isClearable={false}
        maxListboxHeight={LIST_HEIGHT}
        itemHeight={ROW_HEIGHT}
        listboxProps={{
          emptyContent: t("businessInfo.fields.country.noMatch"),
          itemClasses: { base: "min-h-11" },
        }}
        isRequired
        isDisabled={isDisabled}
        validationBehavior="aria"
        isInvalid={isInvalid}
        errorMessage={
          isInvalid ? t("businessInfo.fields.country.required") : ""
        }
        variant="bordered"
        size="lg"
        inputProps={{
          classNames: {
            inputWrapper: "h-14 border-2 bg-white",
            label: "font-medium",
          },
        }}
      >
        {(option) => (
          <AutocompleteItem key={option.code}>{option.name}</AutocompleteItem>
        )}
      </Autocomplete>
    </div>
  );
}
