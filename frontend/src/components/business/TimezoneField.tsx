"use client";

import { useMemo } from "react";
import { Autocomplete, AutocompleteItem } from "@nextui-org/react";
import { getTranslation, useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { ZONE_SEARCH_WORDS, timezoneOptionsFor } from "@/utils/timezones";

const plain = (text: string) =>
  text
    .normalize("NFD")
    .replace(/\p{M}/gu, "")
    .replace(/_/g, " ")
    .trim()
    .toLowerCase();

/**
 * The venue's timezone, found by typing. The full list has over 400 zones, far
 * too many to scroll through on a phone.
 */
export function TimezoneField({
  label,
  placeholder,
  value,
  loaded,
  onChange,
}: {
  label: string;
  placeholder: string;
  value: string;
  /** The zone the page loaded with; it stays in the list after a change. */
  loaded: string;
  onChange: (zone: string) => void;
}) {
  const { locale } = useSimpleLocale();
  const options = useMemo(
    () =>
      timezoneOptionsFor(loaded).map((tz) => ({
        value: tz.value,
        text: tz.offset ? `${tz.label} (${tz.offset})` : tz.label,
      })),
    [loaded],
  );
  // The chosen zone opens the list, not Dubai.
  const items = useMemo(() => {
    const chosen = options.find((option) => option.value === value);
    return chosen
      ? [chosen, ...options.filter((option) => option !== chosen)]
      : options;
  }, [options, value]);
  // "Argentina" finds Buenos Aires: the zone's own name counts too.
  const searchText = useMemo(
    () =>
      new Map(
        options.map(({ text, value: zone }) => [text, plain(`${text} ${zone} ${ZONE_SEARCH_WORDS[zone] ?? ""}`)]),
      ),
    [options],
  );
  const chosenText = items[0]?.value === value ? items[0].text : null;

  return (
    // Tab takes the marked row, which must not happen in a field left empty.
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
        label={label}
        aria-label={label}
        placeholder={placeholder}
        defaultItems={items}
        defaultFilter={(text, typed) =>
          (searchText.get(text) ?? plain(text)).includes(plain(typed))
        }
        selectedKey={value || null}
        // An emptied field is a search that has not started, not a choice.
        onSelectionChange={(key) => {
          if (key != null && key !== value) onChange(String(key));
        }}
        // A tap selects the current name, so that typing replaces it.
        onClick={(event) => {
          const input = event.target;
          if (input instanceof HTMLInputElement && input.value === chosenText) {
            input.select();
          }
        }}
        // Opening the list can scroll the page; that must not end the search.
        popoverProps={{ shouldCloseOnScroll: false }}
        isClearable={false}
        listboxProps={{
          emptyContent: String(
            getTranslation("currencySettings.venue.timezoneNoMatch", locale),
          ),
        }}
        variant="bordered"
        labelPlacement="outside"
        inputProps={{ classNames: { inputWrapper: "bg-white" } }}
      >
        {(option) => (
          <AutocompleteItem key={option.value}>{option.text}</AutocompleteItem>
        )}
      </Autocomplete>
    </div>
  );
}
