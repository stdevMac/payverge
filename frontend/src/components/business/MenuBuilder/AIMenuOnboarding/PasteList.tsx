"use client";

import React, { useId, useMemo, useRef, useState } from "react";
import type { ExtractedMenu } from "@/api/business";
import { btnPrimary } from "@/components/ui/buttonStyles";
import { getTranslation, useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { parseMenuList, toExtractedMenu } from "@/lib/menuListParser";
import CategoryChips from "../components/CategoryChips";

interface PasteListProps {
    /** Owned by the parent, so going back from the review keeps the text. */
    text: string;
    onTextChange: (text: string) => void;
    venueName: string;
    currency: string;
    onReview: (menu: ExtractedMenu) => void;
}

/** Turns a pasted or typed list into a menu to review. Works without AI. */
export default function PasteList({
    text,
    onTextChange,
    venueName,
    currency,
    onReview,
}: PasteListProps) {
    const { locale } = useSimpleLocale();
    const read = (key: string, params?: Record<string, string | number>): string => {
        const value = getTranslation(key, locale, params);
        return Array.isArray(value) ? value[0] ?? key : value;
    };
    const t = (key: string, params?: Record<string, string | number>) =>
        read(`aiMenuOnboarding.pasteList.${key}`, params);

    const fieldId = useId();
    const hintId = useId();
    const errorId = useId();
    const fieldRef = useRef<HTMLTextAreaElement>(null);
    const [showEmpty, setShowEmpty] = useState(false);

    const fallbackCategory = t("fallbackCategory");
    const categories = useMemo(
        () => parseMenuList(text, fallbackCategory, currency),
        [text, fallbackCategory, currency],
    );
    const dishes = categories.flatMap(({ items }) => items);
    const missing = dishes.filter(({ price }) => !price).length;
    const isEmptyError = showEmpty && dishes.length === 0;

    const addHeading = (name: string) => {
        const before = text.trimEnd();
        onTextChange(`${before}${before ? "\n\n" : ""}${name}\n`);
        fieldRef.current?.focus();
    };

    return (
        <form
            className="space-y-4"
            onSubmit={(event) => {
                event.preventDefault();
                if (dishes.length === 0) {
                    setShowEmpty(true);
                    fieldRef.current?.focus();
                    return;
                }
                onReview(toExtractedMenu(categories, venueName, currency));
            }}
        >
            <div>
                <label htmlFor={fieldId} className="block text-base font-semibold text-ink-900">
                    {t("label")}
                </label>
                <p id={hintId} className="mt-1 text-sm text-ink-600">
                    {t("hint")}
                </p>
            </div>
            <CategoryChips
                tString={(key) => read(`businessDashboard.dashboard.menuBuilder.${key}`)}
                onPick={addHeading}
                taken={categories}
            />
            <textarea
                ref={fieldRef}
                id={fieldId}
                value={text}
                onChange={(event) => onTextChange(event.target.value)}
                rows={10}
                placeholder={t("placeholder")}
                aria-describedby={isEmptyError ? `${hintId} ${errorId}` : hintId}
                aria-invalid={isEmptyError || undefined}
                autoCapitalize="sentences"
                className={`block w-full resize-y rounded-2xl border bg-white px-4 py-3 text-base leading-7 text-ink-900 placeholder:text-ink-500 focus:outline-none focus-visible:border-brand focus-visible:ring-2 focus-visible:ring-brand ${
                    isEmptyError ? "border-rose-400" : "border-warm-300"
                }`}
            />
            {isEmptyError ? (
                <p id={errorId} role="alert" className="text-sm text-rose-700">
                    {t("empty")}
                </p>
            ) : null}
            <div className="flex flex-wrap items-center justify-between gap-3">
                <p role="status" className="text-sm text-ink-600">
                    {dishes.length === 0
                        ? ""
                        : dishes.length === 1
                          ? t("oneDish")
                          : t("dishes", { count: dishes.length })}
                    {missing > 0
                        ? ` ${missing === 1 ? t("oneMissing") : t("missing", { count: missing })}`
                        : ""}
                </p>
                <button type="submit" className={btnPrimary}>
                    {t("review")}
                </button>
            </div>
        </form>
    );
}
