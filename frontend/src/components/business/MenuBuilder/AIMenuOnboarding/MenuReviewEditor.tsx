"use client";

import React, { useState, useMemo, useEffect, useRef } from "react";
import { createPortal } from "react-dom";
import {
    Button,
    Card,
    CardBody,
    Input,
    Textarea,
    Chip,
    Image,
    Tooltip,
    Modal,
    ModalContent,
    ModalHeader,
    ModalBody,
    ModalFooter,
    useDisclosure,
} from "@nextui-org/react";
import { ChevronDown, Info, Trash2, Plus, X, Sparkles, ImageIcon, Save, AlertCircle } from "lucide-react";
import { motion, AnimatePresence } from "framer-motion";
import { ExtractedMenu, MenuCategory, MenuItem, MenuSanitizeReport, importExtractedMenu, regenerateMenuItemImage } from "@/api/business";
import { asDollars } from "@/types/money";
import { tryParseLocaleDecimal } from "@/lib/parseLocaleDecimal";
import { amountForInput } from "@/lib/amountForInput";
import { DecimalInput } from "@/components/ui/DecimalInput";
import { useInstance } from "@/hooks/useInstance";
import { btnPrimaryNextUI, btnSecondaryNextUI, touchIconBtn } from "@/components/ui/buttonStyles";
import { PriceSuggestion, isNameTaken } from "../../modals/moneyField";
import { deriveCurrencyPrefix } from "../../delivery/currencyPrefix";
import { mapExtractedMenu, unreadPriceTexts } from "./MenuReviewEditor.transform";
import { useSimpleLocale, getTranslation } from "@/i18n/SimpleTranslationProvider";
import { DIETARY_TAGS } from "@/constants/menu-tags";
import { randomUUID } from "@/lib/randomUUID";
import { getApiErrorCode, getApiErrorStatus, isApiNetworkError, isOfflineError } from "@/utils/apiError";
import { surfaceBackendError } from "@/utils/localizedError";
import { allergenDisplayName } from "@/utils/allergenLabel";
import { RemovableChip } from "./RemovableChip";
import MenuSanitizationReview from "./MenuSanitizationReview";

const quietAction =
    "inline-flex min-h-11 items-center rounded-lg text-left text-sm font-medium text-brand-dark underline-offset-2 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand [@media(hover:hover)_and_(pointer:fine)]:min-h-8";

interface MenuReviewEditorProps {
    businessId: number;
    extractedMenu: ExtractedMenu;
    /** Currency the venue charges in; prices are read and saved in it. */
    currency: string;
    onImport: () => void;
    /** `edited` is true once the operator changed anything here. */
    onCancel: (edited: boolean) => void;
    /** Categories the menu has already; this import is added to them. */
    currentCategories?: { name: string; items?: { name: string }[] }[];
    /** L3-3: parent AI modal must not dismiss while this is true. */
    onSanitizationBlockingChange?: (blocking: boolean) => void;
}

export default function MenuReviewEditor({
    businessId,
    extractedMenu,
    currency,
    onImport,
    onCancel,
    currentCategories = [],
    onSanitizationBlockingChange,
}: MenuReviewEditorProps) {
    const { locale } = useSimpleLocale();
    const t = (key: string, params?: Record<string, string | number>): string => {
        const value = getTranslation(`aiMenuOnboarding.reviewEditor.${key}`, locale, params);
        return Array.isArray(value) ? value[0] ?? key : value;
    };
    const allergenT = (key: string): string => {
        const value = getTranslation(key, locale);
        return Array.isArray(value) ? value[0] ?? key : value;
    };
    const dashboardT = (key: string, params?: Record<string, string | number>): string => {
        const full = `businessDashboard.dashboard.menuBuilder.${key}`;
        const value = getTranslation(full, locale, params);
        return Array.isArray(value) ? value[0] ?? full : value;
    };
    const dietaryLabel = (tag: string): string =>
        DIETARY_TAGS.some(({ id }) => id === tag)
            ? dashboardT(`items.dietaryTagNames.${tag}`)
            : tag;
    const fieldIdentity = (
        name: string,
        fallbackKey: "unnamedItem" | "unnamedCategory",
    ): string => name.trim() || t(fallbackKey);

    const [categories, setCategories] = useState<MenuCategory[]>(() => mapExtractedMenu(extractedMenu, currency));
    // What is typed in each price field, by item id. Kept apart from the price
    // so that "12." is not rewritten to "12" while typing.
    const [priceTexts, setPriceTexts] = useState<Record<string, string>>(() =>
        unreadPriceTexts(extractedMenu, categories, currency),
    );
    const readPrice = (text: string) => tryParseLocaleDecimal(text, { currency });
    const priceUnread = (item: MenuItem) => {
        const text = item.id ? priceTexts[item.id] : undefined;
        return text !== undefined && readPrice(text) === null;
    };

    const priceMissing = (item: MenuItem) => !priceUnread(item) && !(item.price > 0);
    // An add-on may cost nothing, so only a price that cannot be read counts.
    const addOnUnread = (id?: string) => {
        const text = id ? priceTexts[id] : undefined;
        return text !== undefined && readPrice(text) === null;
    };
    const needsAttention = (item: MenuItem) =>
        priceMissing(item) ||
        priceUnread(item) ||
        Boolean(item.options?.some(({ id }) => addOnUnread(id)));

    const aiOff = useInstance().isOff("ai");
    const opened = useRef({ categories, priceTexts });
    const isEdited =
        opened.current.categories !== categories || opened.current.priceTexts !== priceTexts;

    const [skipExisting, setSkipExisting] = useState(false);
    const isOnMenu = (category: MenuCategory) => isNameTaken(category.name, currentCategories);
    const repeated = categories.filter(isOnMenu);
    const isSkipped = (category: MenuCategory) => skipExisting && isOnMenu(category);
    const toImport = categories.filter((category) => !isSkipped(category));

    // Dishes that are on the menu already: importing them adds them again.
    const dishesOnMenu = currentCategories.flatMap(({ items }) => items ?? []);
    const isRepeatedDish = (item: MenuItem) => isNameTaken(item.name, dishesOnMenu);
    const repeatedDishes = toImport.flatMap(({ items }) => items).filter(isRepeatedDish);
    const repeatedNames = () => {
        const names = [...new Set(repeatedDishes.map(({ name }) => name.trim()))];
        const shown = names.slice(0, 5).join(", ");
        return names.length > 5 ? `${shown}…` : shown;
    };
    const { isOpen: isRepeatOpen, onOpen: onRepeatOpen, onClose: onRepeatClose } = useDisclosure();
    // Asked once; trying again after a failed import does not ask again.
    const mayRepeat = useRef(false);

    // Everything starts open; a price that needs work opens its category again.
    const [expanded, setExpanded] = useState(
        () => new Set(categories.map((_, index) => String(index))),
    );
    const fieldId = (id?: string) => `menu-review-price-${id ?? ""}`;
    const showField = (catIndex: number, id?: string) => {
        setExpanded((keys) => new Set(keys).add(String(catIndex)));
        // After the category has had time to open.
        setTimeout(() => {
            const field = document.getElementById(fieldId(id));
            field?.scrollIntoView?.({ block: "center" });
            field?.focus({ preventScroll: true });
        }, 50);
    };

    // An empty description is a small button until it is asked for.
    const [describing, setDescribing] = useState<ReadonlySet<string>>(new Set());
    const descriptionId = (id?: string) => `menu-review-description-${id ?? ""}`;
    const openDescription = (id = "") => {
        setDescribing((ids) => new Set(ids).add(id));
        setTimeout(() => document.getElementById(descriptionId(id))?.focus(), 50);
    };

    // One key for this review: importing it again after a lost answer adds nothing.
    const [importKey] = useState(randomUUID);
    const [isImporting, setIsImporting] = useState(false);
    const [regeneratingImage, setRegeneratingImage] = useState<string | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [sanitizationReview, setSanitizationReview] = useState<MenuSanitizeReport | null>(null);

    // L3-3: tell the parent AI modal to ignore Esc while review owns focus.
    useEffect(() => {
        onSanitizationBlockingChange?.(sanitizationReview !== null);
        return () => onSanitizationBlockingChange?.(false);
    }, [sanitizationReview, onSanitizationBlockingChange]);

    const { isOpen: isDeleteOpen, onOpen: onDeleteOpen, onClose: onDeleteClose } = useDisclosure();
    const [deleteTarget, setDeleteTarget] = useState<{ type: 'category' | 'item'; catIndex: number; itemIndex?: number } | null>(null);

    const totalItems = useMemo(() =>
        categories.reduce((sum, cat) => sum + cat.items.length, 0),
        [categories]
    );

    const removeRepeatedDishes = () => {
        const repeatedSet = new Set(repeatedDishes);
        setCategories((prev) =>
            prev
                .map((category) =>
                    category.items.some((item) => repeatedSet.has(item))
                        ? { ...category, items: category.items.filter((item) => !repeatedSet.has(item)) }
                        : category,
                )
                .filter((category, i) => category.items.length > 0 || prev[i].items.length === 0),
        );
        // Categories that became empty are gone, so the open ones moved.
        setExpanded(new Set(categories.map((_, index) => String(index))));
        onRepeatClose();
    };

    const countOf = (
        count: number,
        key: "categoryCount" | "itemCount" | "missingPrices" | "repeatedDishes",
    ) =>
        t(count === 1 ? `${key}One` : key, { count });
    const missingCount = toImport.flatMap((cat) => cat.items).filter(needsAttention).length;

    const handleCategoryNameChange = (catIndex: number, name: string) => {
        setCategories((prev) => {
            const updated = [...prev];
            updated[catIndex] = { ...updated[catIndex], name };
            return updated;
        });
    };

    const handleItemChange = (catIndex: number, itemIndex: number, field: keyof MenuItem, value: any) => {
        setCategories((prev) => {
            const updated = [...prev];
            const items = [...updated[catIndex].items];
            items[itemIndex] = { ...items[itemIndex], [field]: value };
            updated[catIndex] = { ...updated[catIndex], items };
            return updated;
        });
    };

    const handleDeleteCategory = (catIndex: number) => {
        setDeleteTarget({ type: 'category', catIndex });
        onDeleteOpen();
    };

    const handleDeleteItem = (catIndex: number, itemIndex: number) => {
        setDeleteTarget({ type: 'item', catIndex, itemIndex });
        onDeleteOpen();
    };

    /** The categories after a removed one move up by one. */
    const closeGapAt = (catIndex: number) =>
        setExpanded((keys) => new Set(
            Array.from(keys, Number)
                .filter((key) => key !== catIndex)
                .map((key) => String(key > catIndex ? key - 1 : key)),
        ));

    const confirmDelete = () => {
        if (!deleteTarget) return;

        if (deleteTarget.type === 'category') {
            setCategories((prev) => prev.filter((_, i) => i !== deleteTarget.catIndex));
            closeGapAt(deleteTarget.catIndex);
        } else if (deleteTarget.itemIndex !== undefined) {
            setCategories((prev) => {
                const updated = [...prev];
                updated[deleteTarget.catIndex] = {
                    ...updated[deleteTarget.catIndex],
                    items: updated[deleteTarget.catIndex].items.filter((_, i) => i !== deleteTarget.itemIndex),
                };
                return updated;
            });
        }
        onDeleteClose();
    };

    // A dish without a price can look like a heading. It goes back, with the
    // dishes under it, to the category above. A skipped category is not
    // imported, so nothing goes in there.
    const handleTurnIntoDish = (catIndex: number) => {
        const { name, items } = categories[catIndex];
        const dishes = [newDish(name), ...items];
        let above = catIndex - 1;
        while (above >= 0 && isSkipped(categories[above])) above -= 1;
        if (above < 0) {
            const fallback = getTranslation("aiMenuOnboarding.pasteList.fallbackCategory", locale) as string;
            setCategories((prev) =>
                prev.map((category, i) =>
                    i === catIndex ? { ...category, name: fallback, items: dishes } : category,
                ),
            );
        } else {
            setCategories((prev) =>
                prev
                    .map((category, i) =>
                        i === above
                            ? { ...category, items: [...category.items, ...dishes] }
                            : category,
                    )
                    .filter((_, i) => i !== catIndex),
            );
            closeGapAt(catIndex);
        }
        showField(above < 0 ? catIndex : above, dishes[0].id);
    };

    const handleOptionPrice = (
        catIndex: number,
        itemIndex: number,
        optionId: string,
        text: string,
    ) => {
        setPriceTexts((prev) => ({ ...prev, [optionId]: text }));
        handleItemChange(
            catIndex,
            itemIndex,
            "options",
            categories[catIndex].items[itemIndex].options?.map((option) =>
                option.id === optionId
                    ? { ...option, price_change: asDollars(readPrice(text) ?? 0) }
                    : option,
            ),
        );
    };

    const newDish = (name: string): MenuItem => ({
        id: `new-${Math.random().toString(36).slice(2)}`,
        name,
        description: "",
        price: asDollars(0),
        is_available: true,
        allergens: [],
        dietary_tags: [],
        options: [],
    });

    const handleAddItem = (catIndex: number) => {
        setCategories((prev) => {
            const updated = [...prev];
            updated[catIndex] = {
                ...updated[catIndex],
                items: [...updated[catIndex].items, newDish(t("newItem"))],
            };
            return updated;
        });
    };

    const handleAddCategory = () => {
        setExpanded((keys) => new Set(keys).add(String(categories.length)));
        setCategories((prev) => [
            ...prev,
            { name: t("newCategory") as string, description: "", items: [] },
        ]);
    };

    // Follows the dish by id: rows can be deleted while the photo is made.
    const handleRegenerateImage = async (item: MenuItem) => {
        if (!item.id) return;
        setRegeneratingImage(item.id);

        try {
            const result = await regenerateMenuItemImage(
                businessId,
                item.name,
                item.description,
                undefined,
                // A menu read from a photo has "Vegan" among its allergens. The
                // server picks out the diets that limit what may be pictured.
                [...(item.dietary_tags ?? []), ...(item.allergens ?? [])],
            );
            setCategories((prev) =>
                prev.map((category) => ({
                    ...category,
                    items: category.items.map((row) =>
                        row.id === item.id
                            ? { ...row, image: result.url, images: [result.url] }
                            : row,
                    ),
                })),
            );
        } catch (err: unknown) {
            setError(surfaceBackendError(err, locale, t("errors.generateImage")));
        } finally {
            setRegeneratingImage(null);
        }
    };

    const handleImport = async (confirmSanitization = false) => {
        if (toImport.length === 0) {
            setError(t("errors.nothingToImport"));
            return;
        }
        const stopped = toImport.flatMap((cat) => cat.items).find(needsAttention);
        if (stopped) {
            const catIndex = categories.findIndex((cat) => cat.items.includes(stopped));
            const addOn = stopped.options?.find(({ id }) => addOnUnread(id));
            const isDishPrice = priceMissing(stopped) || priceUnread(stopped);
            setError(
                t(priceMissing(stopped) ? "errors.priceMissing" : "errors.invalidPrice", {
                    name: isDishPrice
                        ? fieldIdentity(stopped.name, "unnamedItem")
                        : addOn?.name ?? "",
                }),
            );
            showField(catIndex, isDishPrice ? stopped.id : addOn?.id);
            return;
        }
        if (repeatedDishes.length > 0 && !mayRepeat.current) {
            onRepeatOpen();
            return;
        }
        setIsImporting(true);
        setError(null);

        try {
            const response = await importExtractedMenu(
                businessId,
                toImport,
                extractedMenu.currency,
                confirmSanitization,
                importKey,
            );
            if (response.requires_confirmation) {
                setSanitizationReview(response.sanitization);
                return;
            }
            setSanitizationReview(null);
            onImport();
        } catch (err: unknown) {
            if (getApiErrorCode(err) === "menu_already_imported") {
                setSanitizationReview(null);
                setError(t("errors.importedAlready"));
                return;
            }
            // The server may have finished without an answer reaching us, so do
            // not claim that nothing was imported. Trying again is safe.
            const mayHaveWorked =
                !isOfflineError(err) &&
                (isApiNetworkError(err) || [502, 504].includes(getApiErrorStatus(err) ?? 0));
            setError(
                mayHaveWorked
                    ? t("errors.importUnknown")
                    : (getApiErrorStatus(err) ?? 500) >= 500
                      ? t("errors.importMenu")
                      : surfaceBackendError(err, locale, t("errors.importMenu")),
            );
        } finally {
            setIsImporting(false);
        }
    };

    return (
        <div className="mx-auto max-w-5xl space-y-6">
            <div>
                <h2 className="text-2xl font-bold text-brand">
                    {t("title")}
                </h2>
                <p className="text-sm font-medium text-ink-600">
                    {[
                        extractedMenu.restaurant_name,
                        countOf(categories.length, "categoryCount"),
                        countOf(totalItems, "itemCount"),
                    ].filter(Boolean).join(" • ")}
                </p>
            </div>

            {currentCategories.length > 0 && (
                <div className="flex gap-3 rounded-2xl border border-brand/15 bg-brand/5 p-4 text-sm text-ink-700">
                    <Info className="mt-0.5 h-4 w-4 shrink-0 text-brand" aria-hidden />
                    <div>
                        <p>
                            {t("addsToMenu")}
                            {repeated.length > 0 && !skipExisting
                                ? ` ${t("joinsExisting", {
                                      names: repeated.map(({ name }) => name.trim()).join(", "),
                                  })}`
                                : ""}
                        </p>
                        {repeated.length > 0 && (
                            <label className="mt-1 flex min-h-11 cursor-pointer items-center gap-3 font-medium">
                                <input
                                    type="checkbox"
                                    checked={skipExisting}
                                    onChange={(e) => setSkipExisting(e.target.checked)}
                                    className="h-5 w-5 shrink-0 accent-brand"
                                />
                                {t("skipExisting", {
                                    names: repeated.map(({ name }) => name).join(", "),
                                })}
                            </label>
                        )}
                    </div>
                </div>
            )}

            {repeatedDishes.length > 0 && (
                <div className="rounded-2xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-900">
                    <p className="font-medium">
                        {countOf(repeatedDishes.length, "repeatedDishes")} {repeatedNames()}
                    </p>
                    <button type="button" onClick={removeRepeatedDishes} className={quietAction}>
                        {t("leaveOutRepeated")}
                    </button>
                </div>
            )}

            <p
                role="status"
                className={
                    missingCount > 0
                        ? "rounded-2xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm font-medium text-amber-900"
                        : "sr-only"
                }
            >
                {missingCount > 0 ? countOf(missingCount, "missingPrices") : ""}
            </p>

            {/* L3-3: portal above the parent AI modal so Esc / focus stay on
                the review; parent is non-dismissable while this is mounted.
                Marked as top layer: without it the parent modal hides the
                review from screen readers and pulls focus back into itself. */}
            {sanitizationReview &&
                typeof document !== "undefined" &&
                createPortal(
                    <div
                        data-react-aria-top-layer="true"
                        className="fixed inset-0 z-[200] flex items-center justify-center bg-ink-950/60 p-4 backdrop-blur-sm"
                        data-testid="menu-sanitization-portal"
                    >
                        <div className="w-full max-w-3xl">
                            <MenuSanitizationReview
                                report={sanitizationReview}
                                translate={t}
                                onConfirm={() => handleImport(true)}
                                onBack={() => setSanitizationReview(null)}
                                isConfirming={isImporting}
                            />
                        </div>
                    </div>,
                    document.body,
                )}

            {/* Categories */}
            <div className="space-y-4">
                {categories.map((category, catIndex) => {
                    const isExpanded = expanded.has(String(catIndex));
                    const categoryName = fieldIdentity(category.name, "unnamedCategory");
                    return (
                    <section
                        key={catIndex}
                        aria-label={category.name}
                        className={`rounded-2xl border border-warm-200/90 bg-white shadow-sm shadow-warm-900/5 ${
                            isSkipped(category) ? "opacity-60" : ""
                        }`}
                    >
                        <div className="flex items-center gap-2 px-4 pt-3">
                            <Input
                                value={category.name}
                                size="sm"
                                variant="underlined"
                                className="min-w-0 flex-1"
                                aria-label={t("categoryNameAria", { name: categoryName })}
                                onChange={(e) => handleCategoryNameChange(catIndex, e.target.value)}
                                classNames={{ input: "text-lg font-bold" }}
                            />
                            <Button
                                isIconOnly
                                size="sm"
                                variant="light"
                                color="danger"
                                className={touchIconBtn}
                                aria-label={t("deleteCategory")}
                                onPress={() => handleDeleteCategory(catIndex)}
                            >
                                <Trash2 className="w-4 h-4" />
                            </Button>
                            <Button
                                isIconOnly
                                size="sm"
                                variant="light"
                                className={touchIconBtn}
                                aria-expanded={isExpanded}
                                aria-label={`${dashboardT(
                                    isExpanded ? "categories.collapse" : "categories.expand",
                                )}: ${categoryName}`}
                                onPress={() =>
                                    setExpanded((keys) => {
                                        const next = new Set(keys);
                                        if (!next.delete(String(catIndex))) next.add(String(catIndex));
                                        return next;
                                    })
                                }
                            >
                                <ChevronDown
                                    className={`h-4 w-4 transition-transform motion-reduce:transition-none ${
                                        isExpanded ? "rotate-180" : ""
                                    }`}
                                    aria-hidden
                                />
                            </Button>
                        </div>
                        <div className="flex flex-wrap items-center gap-x-4 px-4 pb-2">
                            <Chip size="sm" variant="flat" className="shrink-0 bg-brand/10 font-bold text-brand-dark">
                                {isSkipped(category)
                                    ? t("skipped")
                                    : countOf(category.items.length, "itemCount")}
                            </Chip>
                            {isExpanded && !isSkipped(category) && category.name.trim() ? (
                                <button
                                    type="button"
                                    onClick={() => handleTurnIntoDish(catIndex)}
                                    aria-label={t("turnIntoDishAria", { name: categoryName })}
                                    className={quietAction}
                                >
                                    {t("turnIntoDish")}
                                </button>
                            ) : null}
                        </div>
                        {isExpanded ? (
                        <div className="px-2 pb-4 sm:px-4">
                        <div className="space-y-3">
                            <AnimatePresence mode="popLayout">
                                {category.items.map((item, itemIndex) => (
                                    <motion.div
                                        key={item.id || itemIndex}
                                        initial={{ opacity: 0, scale: 0.98 }}
                                        animate={{ opacity: 1, scale: 1 }}
                                        exit={{ opacity: 0, scale: 0.95 }}
                                        transition={{ duration: 0.2 }}
                                    >
                                        <Card className={`border bg-white/75 shadow-none ${
                                            needsAttention(item) && !isSkipped(category)
                                                ? "border-amber-400"
                                                : "border-warm-200/90"
                                        }`}>
                                            <CardBody className="p-3 sm:p-4">
                                                <div className="flex flex-col gap-4 sm:flex-row">
                                                    {/* Without AI there is no photo to show or make here. */}
                                                    {item.image || !aiOff ? (
                                                    <div className="relative h-20 w-20 sm:h-28 sm:w-28 flex-shrink-0 group">
                                                        {item.image ? (
                                                            <div className="relative overflow-hidden rounded-2xl w-full h-full shadow-md">
                                                                <Image
                                                                    src={item.image}
                                                                    alt={item.name}
                                                                    className="w-full h-full object-cover transform scale-100 group-hover:scale-110 transition-transform duration-500"
                                                                />
                                                                <div className="absolute inset-0 bg-black/5 opacity-0 group-hover:opacity-100 transition-opacity" />
                                                            </div>
                                                        ) : (
                                                            <div className="flex h-full w-full items-center justify-center rounded-2xl border-2 border-dashed border-warm-200 bg-warm-100">
                                                                <ImageIcon className="h-8 w-8 text-ink-400" />
                                                            </div>
                                                        )}

                                                        {aiOff ? null : (
                                                        <Tooltip content={t("generateAiImageFor", { name: fieldIdentity(item.name, "unnamedItem") })}>
                                                            <Button
                                                                isIconOnly
                                                                size="sm"
                                                                variant="solid"
                                                                aria-label={t("generateAiImageFor", {
                                                                    name: fieldIdentity(item.name, "unnamedItem"),
                                                                })}
                                                                className="absolute -bottom-2 -right-2 z-20 bg-white text-brand shadow-xl shadow-brand/20 transition-transform hover:scale-110"
                                                                isLoading={regeneratingImage === item.id}
                                                                isDisabled={regeneratingImage !== null}
                                                                onPress={() => handleRegenerateImage(item)}
                                                            >
                                                                <Sparkles className="w-4 h-4" />
                                                            </Button>
                                                        </Tooltip>
                                                        )}
                                                    </div>
                                                    ) : null}

                                                    {/* Details Section */}
                                                    <div className="min-w-0 flex-1 space-y-2">
                                                        <div className="flex flex-wrap items-start gap-x-3 gap-y-2">
                                                            <Input
                                                                value={item.name}
                                                                variant="underlined"
                                                                className="min-w-0 flex-1 basis-full text-lg font-bold sm:basis-0"
                                                                aria-label={t("itemNameAria", {
                                                                    name: fieldIdentity(item.name, "unnamedItem"),
                                                                })}
                                                                onChange={(e) => handleItemChange(catIndex, itemIndex, 'name', e.target.value)}
                                                                classNames={{
                                                                    input: "font-bold text-lg"
                                                                }}
                                                            />
                                                            <div className="flex flex-col items-start gap-1">
                                                            <DecimalInput
                                                                id={fieldId(item.id)}
                                                                value={priceTexts[item.id ?? ""] ?? (item.price > 0 ? amountForInput(item.price, currency, locale) : "")}
                                                                min={0}
                                                                currency={currency}
                                                                isInvalid={priceUnread(item) || priceMissing(item)}
                                                                errorMessage={priceMissing(item) ? t("needsPrice") : priceUnread(item) ? t("checkPrice") : undefined}
                                                                aria-label={t("itemPriceAria", {
                                                                    name: fieldIdentity(item.name, "unnamedItem"),
                                                                })}
                                                                variant="bordered"
                                                                size="sm"
                                                                className="w-40"
                                                                startContent={
                                                                    <span className="text-sm font-bold text-ink-500">
                                                                        {deriveCurrencyPrefix(currency, "symbol")}
                                                                    </span>
                                                                }
                                                                classNames={{ input: "font-bold text-lg text-brand" }}
                                                                onValueChange={(val) => {
                                                                    setPriceTexts((prev) => ({ ...prev, [item.id ?? ""]: val }));
                                                                    handleItemChange(
                                                                        catIndex,
                                                                        itemIndex,
                                                                        'price',
                                                                        asDollars(readPrice(val) ?? 0),
                                                                    );
                                                                }}
                                                            />
                                                            <PriceSuggestion
                                                                value={priceTexts[item.id ?? ""] ?? ""}
                                                                currency={currency}
                                                                tString={dashboardT}
                                                                onAccept={(text) => {
                                                                    setPriceTexts((prev) => ({ ...prev, [item.id ?? ""]: text }));
                                                                    handleItemChange(catIndex, itemIndex, "price", asDollars(readPrice(text) ?? 0));
                                                                }}
                                                            />
                                                            </div>
                                                            <Button
                                                                isIconOnly
                                                                size="sm"
                                                                variant="light"
                                                                color="danger"
                                                                aria-label={t("deleteItem")}
                                                                onPress={() => handleDeleteItem(catIndex, itemIndex)}
                                                                className={`${touchIconBtn} ml-auto`}
                                                            >
                                                                <Trash2 className="h-4 w-4" aria-hidden />
                                                            </Button>
                                                        </div>

                                                        {item.description || describing.has(item.id ?? "") ? (
                                                            <Textarea
                                                                id={descriptionId(item.id)}
                                                                value={item.description}
                                                                variant="flat"
                                                                size="sm"
                                                                minRows={1}
                                                                placeholder={t("descriptionPlaceholder")}
                                                                aria-label={t("itemDescriptionAria", {
                                                                    name: fieldIdentity(item.name, "unnamedItem"),
                                                                })}
                                                                className="text-sm"
                                                                onChange={(e) => handleItemChange(catIndex, itemIndex, 'description', e.target.value)}
                                                                // Clearing the text must not take the field away.
                                                                onFocus={() => setDescribing((ids) => new Set(ids).add(item.id ?? ""))}
                                                                classNames={{
                                                                    input: "bg-transparent",
                                                                    inputWrapper: "bg-warm-50/70"
                                                                }}
                                                            />
                                                        ) : (
                                                            <button
                                                                type="button"
                                                                onClick={() => openDescription(item.id)}
                                                                aria-label={t("addDescriptionAria", {
                                                                    name: fieldIdentity(item.name, "unnamedItem"),
                                                                })}
                                                                className={quietAction}
                                                            >
                                                                {t("addDescription")}
                                                            </button>
                                                        )}

                                                        {/* Allergens and Tags */}
                                                        {item.allergens?.length || item.dietary_tags?.length ? (
                                                        <div className="flex flex-wrap gap-2">
                                                            <AnimatePresence>
                                                                {item.allergens?.map((allergen, i) => (
                                                                    <motion.div
                                                                        key={allergen}
                                                                        initial={{ opacity: 0, scale: 0.8 }}
                                                                        animate={{ opacity: 1, scale: 1 }}
                                                                        exit={{ opacity: 0, scale: 0.8 }}
                                                                    >
                                                                        <RemovableChip
                                                                            removeLabel={t("removeLabel", {
                                                                                label: allergenDisplayName(allergen, allergenT, locale),
                                                                                name: fieldIdentity(item.name, "unnamedItem"),
                                                                            })}
                                                                            onRemove={() => {
                                                                                const newAllergens = item.allergens?.filter((_, idx) => idx !== i);
                                                                                handleItemChange(catIndex, itemIndex, 'allergens', newAllergens);
                                                                            }}
                                                                            className="bg-amber-100 font-medium text-amber-700"
                                                                        >
                                                                            {allergenDisplayName(allergen, allergenT, locale)}
                                                                        </RemovableChip>
                                                                    </motion.div>
                                                                ))}
                                                            </AnimatePresence>
                                                            {item.dietary_tags?.map((tag) => (
                                                                <RemovableChip
                                                                    key={tag}
                                                                    removeLabel={t("removeLabel", {
                                                                        label: dietaryLabel(tag),
                                                                        name: fieldIdentity(item.name, "unnamedItem"),
                                                                    })}
                                                                    onRemove={() =>
                                                                        handleItemChange(
                                                                            catIndex,
                                                                            itemIndex,
                                                                            "dietary_tags",
                                                                            item.dietary_tags?.filter((other) => other !== tag),
                                                                        )
                                                                    }
                                                                    className="bg-emerald-50 font-medium text-emerald-800"
                                                                >
                                                                    {dietaryLabel(tag)}
                                                                </RemovableChip>
                                                            ))}
                                                        </div>
                                                        ) : null}

                                                        {item.options?.length ? (
                                                            <ul aria-label={t("addOns")} className="space-y-2">
                                                                {item.options.map((option) => (
                                                                    <li key={option.id ?? option.name} className="flex items-center gap-3">
                                                                        <span className="min-w-0 flex-1 text-sm text-ink-700">{option.name}</span>
                                                                        <DecimalInput
                                                                            id={fieldId(option.id)}
                                                                            aria-label={t("itemPriceAria", { name: option.name })}
                                                                            value={priceTexts[option.id ?? ""] ?? amountForInput(option.price_change ?? 0, currency, locale)}
                                                                            currency={currency}
                                                                            isInvalid={addOnUnread(option.id)}
                                                                            errorMessage={addOnUnread(option.id) ? t("needsPrice") : undefined}
                                                                            variant="bordered"
                                                                            size="sm"
                                                                            className="w-40"
                                                                            startContent={
                                                                                <span className="text-sm text-ink-500">
                                                                                    {deriveCurrencyPrefix(currency, "symbol")}
                                                                                </span>
                                                                            }
                                                                            onValueChange={(text) =>
                                                                                option.id && handleOptionPrice(catIndex, itemIndex, option.id, text)
                                                                            }
                                                                        />
                                                                    </li>
                                                                ))}
                                                            </ul>
                                                        ) : null}
                                                    </div>
                                                </div>
                                            </CardBody>
                                        </Card>
                                    </motion.div>
                                ))}
                            </AnimatePresence>

                            {/* Add Item Button */}
                            <motion.div whileHover={{ scale: 1.01 }} whileTap={{ scale: 0.99 }}>
                                <Button
                                    variant="flat"
                                    className="h-12 w-full rounded-xl border-2 border-dashed border-brand/20 bg-brand/10 font-bold text-brand hover:border-brand/50"
                                    startContent={<Plus className="w-5 h-5" />}
                                    onPress={() => handleAddItem(catIndex)}
                                >
                                    {t("addItem")}
                                </Button>
                            </motion.div>
                        </div>
                        </div>
                        ) : null}
                    </section>
                    );
                })}
            </div>

            {/* Add Category */}
            <motion.div
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                className="flex justify-center pt-4"
            >
                <Button
                    variant="bordered"
                    size="lg"
                    className="h-16 w-full rounded-2xl border-2 border-dashed border-warm-300 font-bold text-ink-700 transition-all hover:border-brand hover:text-brand"
                    startContent={<Plus className="w-6 h-6" />}
                    onPress={handleAddCategory}
                >
                    {t("addCategory")}
                </Button>
            </motion.div>

            {/* At the foot of the dialog, over its bottom padding, so the price
                that is being typed stays in sight above the keyboard. */}
            <div className="sticky -bottom-6 z-30 -mx-6 -mb-6 border-t border-warm-200 bg-warm-50 px-6 py-3">
                <AnimatePresence>
                    {error && (
                        <motion.div
                            initial={{ opacity: 0, height: 0 }}
                            animate={{ opacity: 1, height: "auto" }}
                            exit={{ opacity: 0, height: 0 }}
                            role="alert"
                        >
                            <Card className="mb-3 border-rose-200 bg-rose-50 shadow-none">
                                <CardBody className="flex flex-row items-center gap-3 px-4 py-2">
                                    <AlertCircle className="h-5 w-5 shrink-0 text-rose-600" aria-hidden />
                                    <div className="flex-1">
                                        <span className="font-medium text-rose-700">{error}</span>
                                    </div>
                                    <Button isIconOnly size="sm" variant="light" className={touchIconBtn} aria-label={t("dismissError")} onPress={() => setError(null)}>
                                        <X className="w-4 h-4" />
                                    </Button>
                                </CardBody>
                            </Card>
                        </motion.div>
                    )}
                </AnimatePresence>
                <div className="flex gap-3 sm:justify-end">
                    <Button
                        variant="bordered"
                        radius="full"
                        onPress={() => onCancel(isEdited)}
                        className={`h-11 flex-1 sm:flex-none ${btnSecondaryNextUI}`}
                    >
                        {t("cancel")}
                    </Button>
                    <Button
                        radius="full"
                        onPress={() => handleImport(false)}
                        isLoading={isImporting}
                        isDisabled={sanitizationReview !== null}
                        className={`h-11 flex-1 sm:flex-none ${btnPrimaryNextUI}`}
                        startContent={!isImporting && <Save className="h-4 w-4 shrink-0" aria-hidden />}
                    >
                        {t("import")}
                    </Button>
                </div>
            </div>

            <Modal
                isOpen={isRepeatOpen}
                onClose={onRepeatClose}
                backdrop="blur"
                classNames={{ base: "rounded-3xl border border-warm-200 bg-white" }}
            >
                <ModalContent>
                    <ModalHeader className="text-lg font-semibold">
                        {t("repeatedTitle")}
                    </ModalHeader>
                    <ModalBody className="text-sm text-ink-700">
                        <p>
                            {countOf(repeatedDishes.length, "repeatedDishes")} {repeatedNames()}
                        </p>
                    </ModalBody>
                    <ModalFooter className="flex-col gap-3 sm:flex-row sm:flex-wrap">
                        <Button radius="full" className={`h-11 ${btnSecondaryNextUI}`} onPress={onRepeatClose}>
                            {t("keep")}
                        </Button>
                        <Button
                            radius="full"
                            className={`h-11 ${btnSecondaryNextUI}`}
                            onPress={() => {
                                mayRepeat.current = true;
                                onRepeatClose();
                                void handleImport(false);
                            }}
                        >
                            {t("addRepeated")}
                        </Button>
                        <Button radius="full" className={`h-11 ${btnPrimaryNextUI}`} onPress={removeRepeatedDishes}>
                            {t("leaveOutRepeated")}
                        </Button>
                    </ModalFooter>
                </ModalContent>
            </Modal>

            {/* Delete Confirmation Modal */}
            <Modal
                isOpen={isDeleteOpen}
                onClose={onDeleteClose}
                backdrop="blur"
                classNames={{
                    base: "rounded-3xl border border-warm-200 bg-white/95 backdrop-blur-xl",
                }}
            >
                <ModalContent>
                    <ModalHeader className="text-lg font-semibold">
                        {t(
                            deleteTarget?.type === "category"
                                ? "confirmDeleteCategory"
                                : "confirmDeleteItem",
                        )}
                    </ModalHeader>
                    <ModalFooter className="gap-3">
                        <Button variant="flat" onPress={onDeleteClose} className="h-12 rounded-xl px-6 font-bold">
                            {t("keep")}
                        </Button>
                        <Button color="danger" onPress={confirmDelete} className="h-12 rounded-xl px-6 font-bold shadow-lg shadow-rose-500/20">
                            {t("deleteButton")}
                        </Button>
                    </ModalFooter>
                </ModalContent>
            </Modal>
        </div>
    );
}
