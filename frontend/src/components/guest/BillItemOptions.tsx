"use client";

import React from "react";
import type { MenuItemOption } from "@/api/business";
import { CurrencyPrice } from "../common/CurrencyConverter";

interface BillItemOptionsProps {
  options?: Pick<MenuItemOption, "name" | "price_change">[] | null;
  defaultCurrency: string;
  displayCurrency: string;
  locale: string;
}

/**
 * The extras chosen for a dish, each with its price, so "1 × 12.50" adds up to
 * the 14.50 beside it. Prices are per dish, like the price above them.
 */
export function BillItemOptions({
  options,
  defaultCurrency,
  displayCurrency,
  locale,
}: BillItemOptionsProps) {
  if (!options?.length) return null;
  return (
    <ul className="mt-1 space-y-0.5 text-xs text-ink-600">
      {options.map((option, index) => (
        <li key={`${option.name}-${index}`} dir="auto">
          {option.name}
          {option.price_change ? (
            <span className="ms-1.5 font-mono tabular-nums text-ink-500">
              <bdi dir="ltr">
                {option.price_change > 0 ? "+" : "-"}
                <CurrencyPrice
                  amount={Math.abs(option.price_change)}
                  fromCurrency={defaultCurrency}
                  displayCurrency={displayCurrency}
                  locale={locale}
                />
              </bdi>
            </span>
          ) : null}
        </li>
      ))}
    </ul>
  );
}
