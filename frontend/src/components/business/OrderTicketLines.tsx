import React from "react";
import type { OrderItem } from "@/api/orders";
import type { Locale } from "@/i18n/config";
import { localizeItemNote } from "@/utils/kitchenTicketCopy";

type LineOption = { name: string; price_change?: number };

interface OrderLineExtrasProps {
  options?: readonly LineOption[] | null;
  specialRequests?: string | null;
  /** Given, a paid extra shows its price: "+ Bacon (+$2.00)". */
  formatMoney?: (amount: number) => string;
  className?: string;
}

/** What the guest chose or wrote for one dish, below its name. */
export function OrderLineExtras({
  options,
  specialRequests,
  formatMoney,
  className = "",
}: OrderLineExtrasProps) {
  const request = specialRequests?.trim();
  if (!options?.length && !request) return null;
  return (
    <div className={`text-xs leading-5 ${className}`.trim()}>
      {options?.map((option, index) => {
        const change = Number(option.price_change) || 0;
        return (
          <p key={index} className="text-ink-600">
            + {option.name}
            {formatMoney && change !== 0
              ? ` (${change > 0 ? "+" : "\u2212"}${formatMoney(Math.abs(change))})`
              : null}
          </p>
        );
      })}
      {request ? (
        <p className="break-words font-medium text-amber-800">
          &quot;{request}&quot;
        </p>
      ) : null}
    </div>
  );
}

interface OrderTicketLinesProps {
  items: readonly OrderItem[];
  locale: Locale;
  formatMoney?: (amount: number) => string;
  className?: string;
}

/** Every dish of an order with its options and requests, for an approval card. */
export function OrderTicketLines({
  items,
  locale,
  formatMoney,
  className = "",
}: OrderTicketLinesProps) {
  return (
    <ul className={`space-y-1.5 ${className}`.trim()}>
      {items.map((item, index) => (
        <li key={index} className="flex gap-2 text-sm text-ink-800">
          <span className="font-semibold tabular-nums text-ink-950">
            {item.quantity}×
          </span>
          <div className="min-w-0 flex-1">
            <span className="break-words">{item.menu_item_name}</span>
            <OrderLineExtras
              options={item.options}
              specialRequests={localizeItemNote(item.special_requests, locale)}
              formatMoney={formatMoney}
            />
          </div>
        </li>
      ))}
    </ul>
  );
}
