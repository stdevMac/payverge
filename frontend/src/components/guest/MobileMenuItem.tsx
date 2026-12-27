"use client";
import NextImage from "next/image";

import React from "react";
import { Button, Chip } from "@nextui-org/react";
import { Plus, Check } from "lucide-react";
import { MenuItem, Offer } from "../../api/business";
import { ImageCarousel } from "./ImageCarousel";
import { CurrencyPrice } from "../common/CurrencyConverter";
import { ALLERGENS, DIETARY_TAGS } from "../../constants/menu-tags";
import { AlertCircle } from "lucide-react";
import {
  isInventoryEightySix,
  isMenuItemOrderable,
  isVenueClosedState,
  shouldShowItemInventoryWarningBadge,
  shouldShowItemPromotionOffers,
  shouldShowItemUnavailableBadge,
} from "./menuItemAvailability";
import { formatControlName } from "@/components/ui/namedControl";

interface MobileMenuItemProps {
  item: MenuItem & {
    item_type?: "menu_item" | "bundle";
    bundle_id?: number;
    promotion_offers?: Offer[];
    orderability_state?: string;
  };
  isAnimating: boolean;
  isAdded: boolean;
  quantity: number;
  defaultCurrency: string;
  displayCurrency: string;
  /** Guest BCP-47 locale for money formatting (PG-8). */
  locale: string;
  onItemClick: (item: MenuItem) => void;
  onAddToCart?: () => void;
  isOrderingEnabled?: boolean;
  /** Parent Closed Mode flag; also derived from item.orderability_state. */
  venueClosed?: boolean;
  t: (key: string, params?: Record<string, string | number>) => string;
}

export const MobileMenuItem: React.FC<MobileMenuItemProps> = ({
  item,
  isAnimating,
  isAdded,
  quantity,
  defaultCurrency,
  displayCurrency,
  locale,
  onItemClick,
  onAddToCart,
  isOrderingEnabled = true,
  venueClosed: venueClosedProp,
  t,
}) => {
  const getItemImages = (item: MenuItem): string[] => {
    const images: string[] = [];

    // Add main image first if it exists
    if (item.image && item.image.trim() !== "") {
      images.push(item.image.trim());
    }

    // Add images from the array, filtering out duplicates
    if (item.images && Array.isArray(item.images)) {
      item.images.forEach((img) => {
        if (img && img.trim() !== "" && !images.includes(img.trim())) {
          images.push(img.trim());
        }
      });
    }

    return images;
  };

  const isBundleItem =
    item.item_type === "bundle" ||
    !!item.bundle_id ||
    (typeof item.id === "string" && item.id.startsWith("bundle:"));
  const venueClosed =
    Boolean(venueClosedProp) || isVenueClosedState(item.orderability_state);
  const showUnavailableBadge = shouldShowItemUnavailableBadge({
    orderabilityState: item.orderability_state,
    venueClosed,
    isAvailable: item.is_available,
    inventoryStatus: item.inventory_status,
  });
  const showInventoryWarning = shouldShowItemInventoryWarningBadge({
    orderabilityState: item.orderability_state,
    venueClosed,
  });
  const itemOrderable = isMenuItemOrderable(item);
  // A long word needs the room of the plus sign on a small phone.
  const addLabel = t("menu.add");
  const promotionOffers =
    shouldShowItemPromotionOffers(venueClosed) &&
    Array.isArray(item.promotion_offers)
      ? item.promotion_offers
      : [];

  return (
    <div
      className={`relative ${itemOrderable ? "bg-white" : "bg-warm-50"} rounded-2xl overflow-hidden transition-all duration-200 shadow-sm hover:shadow-md ${isAnimating ? "ring-2 ring-emerald-500 shadow-lg" : ""}`}
    >
      {/* Picture beside the text, or above it when large text needs the width. */}
      <div className="flex flex-wrap gap-x-4 gap-y-3 p-4">
        {/* Compact Image — dimmed when unavailable; the text keeps full contrast */}
        <div className={`relative flex-shrink-0 ${itemOrderable ? "" : "opacity-60"}`}>
          <ImageCarousel
            key={`carousel-${item.id || item.name}`}
            images={getItemImages(item)}
            itemName={item.name}
            size="fill"
            className="h-24 w-24"
          />
          {getItemImages(item).length > 1 && (
            <div className="absolute bottom-1.5 end-1.5 bg-black/70 text-white text-xs px-1.5 py-0.5 rounded-md font-medium">
              {getItemImages(item).length}
            </div>
          )}
        </div>

        {/* Content */}
        <div className="flex min-w-0 flex-[1_1_9rem] flex-col">
          {/* Title and Price Row */}
          <div className="mb-1.5 flex flex-wrap items-start justify-between gap-x-3">
            <div className="min-w-[6rem] flex-1">
              <h3>
                <button
                  type="button"
                  aria-label={t("accessibility.openItem", { name: item.name })}
                  // RSP-1: `py-1 -my-1` expands the tap target from 20px to 28px
                  // (WCAG 2.5.8 AA floor is 24) while the negative margin cancels
                  // the padding, so the rendered layout is byte-identical. This is
                  // the primary ordering interaction on a phone and the card around
                  // it is an inert <div>, so this button is the only way in.
                  dir="auto"
                  className="block text-start rtl:[text-align:right] text-base font-semibold text-ink-900 line-clamp-3 leading-tight py-1 -my-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand"
                  onClick={(event) => {
                    event.stopPropagation();
                    onItemClick(item);
                  }}
                >
                  {item.name}
                </button>
              </h3>
              <div className="flex flex-wrap gap-1 mt-1">
                {isBundleItem && (
                  <Chip
                    size="sm"
                    variant="flat"
                    className="text-[10px] h-5 px-2 bg-brand/10 text-brand-dark border border-brand/20"
                  >
                    {t("menu.bundles.badge")}
                  </Chip>
                )}
                {promotionOffers.slice(0, 2).map((offer) => (
                  <Chip
                    key={offer.id || `${offer.name}-${offer.target_id || "all"}`}
                    size="sm"
                    variant="flat"
                    className="text-[10px] h-5 px-2 bg-amber-50 text-amber-700 border border-amber-200"
                  >
                    {offer.name}
                  </Chip>
                ))}
                {promotionOffers.length > 2 && (
                  <Chip
                    size="sm"
                    variant="flat"
                    className="text-[10px] h-5 px-2 bg-amber-50 text-amber-700 border border-amber-200"
                  >
                    +{promotionOffers.length - 2}
                  </Chip>
                )}
              </div>
            </div>
            <div className="whitespace-nowrap text-base font-bold text-ink-900">
              <CurrencyPrice
                amount={item.price || 0}
                fromCurrency={defaultCurrency}
                displayCurrency={displayCurrency}
                locale={locale}
              />
            </div>
          </div>

          {/* Description */}
          {item.description && (
            <p dir="auto" className="text-sm text-ink-600 line-clamp-2 mb-3 leading-relaxed">
              {item.description}
            </p>
          )}

          {/* Tags and Add Button Row */}
          <div className="mt-auto flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
            {/* Dietary Tags, Allergens, and Options Indicator */}
            <div className="flex flex-1 flex-wrap gap-1.5">
              {showInventoryWarning && (
                <span className="rounded-full bg-amber-100 px-2 py-1 text-xs font-medium text-amber-800">
                  {t("menu.lowStock")}
                </span>
              )}
              {item.allergens && item.allergens.length > 0 && (
                <div className="flex flex-wrap gap-1">
                  {item.allergens.slice(0, 3).map((allergenId, idx) => {
                    const allergen = ALLERGENS.find(a => a.id === allergenId);
                    const label = allergen ? t("menu." + allergen.name) : allergenId;
                    return (
                      <div
                        key={idx}
                        className="flex items-center gap-1 bg-rose-50 px-1.5 py-0.5 rounded border border-rose-200/70"
                        title={label}
                      >
                        {allergen?.icon ? (
                          <NextImage src={allergen.icon} alt="" aria-hidden="true" width={12} height={12} className="w-3 h-3" />
                        ) : (
                          <AlertCircle className="w-2.5 h-2.5 text-rose-700" aria-hidden="true" />
                        )}
                        <span className="whitespace-nowrap text-[10px] font-medium text-rose-700 leading-none">{label}</span>
                      </div>
                    );
                  })}
                  {item.allergens.length > 3 && (
                    <div className="flex items-center bg-rose-50 px-1.5 py-0.5 rounded border border-rose-200/70">
                      <span className="whitespace-nowrap text-[10px] font-medium text-rose-700 leading-none">
                        {t("menu.moreAllergens", { count: item.allergens.length - 3 })}
                      </span>
                    </div>
                  )}
                </div>
              )}
              {item.dietary_tags && item.dietary_tags.length > 0 && (
                <>
                  {/* All of them: a missing gluten-free tag costs an order. */}
                  {item.dietary_tags
                    .map((tagId, index) => {
                      const tag = DIETARY_TAGS.find(t => t.id === tagId);
                      return (
                        <Chip
                          key={index}
                          size="sm"
                          variant="flat"
                          className="text-[10px] h-6 px-1.5 bg-emerald-50 text-emerald-800 font-medium"
                        >
                          {tag ? t("menu." + tag.name) : tagId}
                        </Chip>
                      );
                    })}
                </>
              )}
              {item.options && item.options.length > 0 && (
                <Chip
                  size="sm"
                  variant="flat"
                  className="text-xs h-6 px-2 bg-brand/10 text-brand-dark border border-brand/20 font-medium"
                >
                  {t("menu.customizable")} ({item.options.length})
                </Chip>
              )}
            </div>

            {showUnavailableBadge && (
              <span className="rounded-full bg-rose-50 px-3 py-1 text-sm font-medium text-rose-700">
                {isInventoryEightySix({
                  orderabilityState: item.orderability_state,
                  inventoryStatus: item.inventory_status,
                })
                  ? t("menu.outOfStock")
                  : t("menu.unavailable")}
              </span>
            )}

            {/* Add Button - Only show if ordering is enabled */}
            {itemOrderable && onAddToCart && isOrderingEnabled && (
              <Button
                size="md"
                color={isAdded ? "success" : "default"}
                variant={isAdded ? "flat" : "solid"}
                className={`ms-auto h-auto min-h-11 min-w-[80px] whitespace-normal font-semibold shadow-sm ${isAdded
                  ? "bg-emerald-50 text-emerald-800 border border-emerald-200"
                  : "bg-brand text-white hover:bg-brand-dark"
                  }`}
                aria-label={formatControlName(
                  isAdded ? t("menu.added") : t("menu.add"),
                  item.name,
                )}
                onPress={() => {
                  if (onAddToCart) {
                    onAddToCart();
                  }
                }}
              >
                {/* Both labels share one cell, so the button keeps its size and
                    place and a quick second tap still lands on it. */}
                <span className="grid text-sm">
                  <span
                    aria-hidden={isAdded}
                    className={`col-start-1 row-start-1 flex items-center justify-center gap-2 ${isAdded ? "invisible" : ""}`}
                  >
                    {addLabel.length <= 7 ? (
                      <Plus className="h-4 w-4 flex-shrink-0" />
                    ) : null}
                    {addLabel}
                  </span>
                  <span
                    aria-hidden={!isAdded}
                    className={`col-start-1 row-start-1 flex flex-wrap items-center justify-center gap-x-2 ${isAdded ? "" : "invisible"}`}
                  >
                    <Check className="h-4 w-4 flex-shrink-0" />
                    {t("menu.added")}
                    <span className="rounded-full bg-emerald-700 px-1.5 text-xs font-bold tabular-nums leading-5 text-white">
                      {quantity || 1}
                    </span>
                  </span>
                </span>
              </Button>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
