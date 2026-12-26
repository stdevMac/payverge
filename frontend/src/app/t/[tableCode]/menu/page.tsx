"use client";

import React, {
  useState,
  useEffect,
  useCallback,
  useMemo,
  useRef,
} from "react";
import { Button, Spinner, Image } from "@nextui-org/react";
import {
  ArrowLeft,
  ShoppingCart,
  Filter,
  X,
  Info,
} from "lucide-react";
import { useParams } from "next/navigation";
import Link from "next/link";
import dynamic from "next/dynamic";
import toast from "react-hot-toast";
import PersistentGuestNav from "../../../../components/navigation/PersistentGuestNav";
import CallWaiterButton from "../../../../components/guest/CallWaiterButton";
import { CurrencyPrice } from "../../../../components/common/CurrencyConverter";
import { convertAmount } from "../../../../api/currency";
import {
  formatConvertedGuestCurrency,
  isolateBidi,
  normalizeGuestLocale,
} from "@/utils/guestCurrencyFormatter";
import OptionalWidget from "@/components/shared/OptionalWidget";
import { shouldShowAiWaiter } from "./aiGate";
import { MenuFilterToggles } from "@/components/guest/MenuFilterToggles";
import {
  GUEST_MENU_FILTERS_PANEL_ID,
  GUEST_MENU_HEADER_OFFSET_PX,
  guestMenuChromeBarPaddingClass,
  guestMenuChromeShowsTableLabel,
  guestMenuChromeTitleClass,
} from "./guestMenuChrome";
import {
  loadGuestMenuDependencies,
  resolveGuestTableSettlement,
  MENU_DEPENDENCY_TIMEOUT_MS,
  shouldShowMenuLoadingGate,
} from "./guestMenuLoad";
import MenuViewRadiogroup from "./_components/MenuViewRadiogroup";
import GuestQuoteStatus from "./_components/GuestQuoteStatus";
import { GuestMenuSearchField } from "./_components/GuestMenuSearchField";

// Lazy load heavy components

const GuestMenuViews = dynamic(
  () =>
    import("../../../../components/guest/GuestMenuViews").then((mod) => ({
      default: mod.GuestMenuViews,
    })),
  {
    loading: () => (
      <div className="flex justify-center p-8">
        <Spinner size="lg" role="status" />
      </div>
    ),
  },
);

const AiWaiter = dynamic(
  () =>
    import("../../../../components/guest/AiWaiter").then((mod) => ({
      default: mod.AiWaiter,
    })),
  { ssr: false, loading: () => null },
);
import {
  BillWithItemsResponse,
  getTableByCode,
  getOpenBillByTableCode,
  getMenuByTableCode,
  getBusinessByTableCode,
  getBillByNumber,
  guestBillRef,
  tryGuestBillRef,
  setBillFiscalCustomerByNumber,
} from "../../../../api/bills";
import {
  emptyFiscalIdentity,
  fiscalIdentityToPayload,
  type FiscalIdentityValue,
} from "@/components/common/FiscalIdentityFields";
import { shouldShowFiscalIdentityFields } from "@/lib/fiscalIdentityAvailability";
import {
  Business,
  MenuCategory,
  MenuItem,
  Offer,
  Bundle,
  BundleItemRef,
  MenuItemOption,
} from "../../../../api/business";
import {
  createGuestOrder,
  type GuestCheckoutResult,
  type Orderability,
  type OrderDraft,
} from "../../../../api/orders";
import { useOrderQuote } from "@/hooks/useOrderQuote";
import { useOriginalMenuTexts } from "@/hooks/useOriginalMenuTexts";
import { useGuestBillSync } from "@/hooks/useGuestBillSync";
import { useKeepScroll } from "@/hooks/useKeepScroll";
import { usePublishedHeight } from "@/hooks/usePublishedHeight";
import { focusAfterDialog } from "@/lib/focusAfterDialog";
import type { PromoOffer } from "../../../../api/promo";
import { useGuestTranslation } from "../../../../i18n/GuestTranslationProvider";
import { readGuestLocaleCookie } from "../../../../i18n/guestLocaleResolver";
import {
  nextGuestMenuLanguage,
  resolveGuestMenuLanguage,
} from "../../../../i18n/localeRegistry";
import {
  canonicalPendingCartTableCode,
  type PendingCartIntent,
} from "@/components/guest/pendingCartIntent";
import { getRouteParam } from "@/utils/nextRouteParams";
import { guestTableName } from "@/lib/tableLabel";
import type { AiWaiterCartActionOutcome } from "@/components/guest/AiWaiter";
import type { DishToOpen } from "@/components/guest/GuestMenuViews";
import { requiredOptionsNotInCart } from "@/lib/requiredOptions";
import {
  isBusinessClosedFromOrderability,
  isGuestOrderingEnabled,
} from "@/lib/guestBusinessClosed";
import { guestTextMatchesSearch, normalizeGuestSearch } from "@/lib/guestSearch";
import {
  filterGuestMerchOffers,
  filterGuestSellableBundles,
  filterGuestSellableOffers,
  offerMatchesMenuItem,
} from "@/lib/guestPromotionAvailability";
import GuestClosedBanner from "@/components/guest/GuestClosedBanner";
import {
  blockedReasonKind,
  type BlockedReasonKind,
} from "@/components/guest/menuItemAvailability";
import CartBar from "./_components/CartBar";
import CartModal from "./_components/CartModal";
import { ORDER_CANCELLED_TOAST_ID } from "@/components/guest/guestPaymentToast";
import GuestBusyScreen from "@/components/guest/GuestBusyScreen";
import {
  isRefusedRead,
  recallOpenBill,
  recallTable,
  rememberOpenBill,
  rememberTable,
} from "@/lib/guest/guestReadMemory";
import GuestOrderStrip from "@/components/guest/GuestOrderStrip";
import {
  useFollowedGuestBill,
  useGuestOrderStatus,
  voidedBillReason,
} from "@/components/guest/useGuestOrderStatus";
import { getApiErrorData } from "@/utils/apiError";
import { useRateLimitRetry } from "@/hooks/useRateLimitRetry";
import {
  guestOrderErrorInfo,
  presentGuestOrderError,
  GUEST_ORDER_QUANTITY_CAP,
  GUEST_BUNDLE_QUANTITY_SOFT_MAX,
} from "@/lib/guestOrderErrors";
import {
  buildGuestOrderItems,
  buildCartSignature,
  cartItemContainsBlockedMenuItem,
} from "./_orderSubmission";
import {
  abandonOrderSubmission,
  clearOrderSubmission,
  forgetOrderKeys,
  nextOrderSubmission,
  type OrderSubmission,
} from "./_orderSubmissionKey";
import {
  allergenOfFilter,
  bundleMatchesFilters,
  dishMatchesFilters,
  menuFiltersFor,
} from "./_menuFilters";
import { applyQuotedPrices } from "./_cartPrices";
import { ALLERGENS } from "@/constants/menu-tags";
import CategoryTabs from "@/components/menu/CategoryTabs";
import type { CartItem, CartMenuItem, StoredCart } from "./_types";
import { roundDollars } from "@/types/money";
import { BundleChoiceDialog } from "@/components/guest/BundleChoices";
import {
  bundleChoicesKey,
  bundleDishesToChoose,
  bundleExtras,
  bundleNeedsChoice,
  type BundleChoice,
  type BundleDish,
} from "@/lib/bundleChoices";
import {
  GuestMenuTableScope,
  menuRouteScopeKey,
  PendingCartAppliedNotice,
  PendingCartRouteConsumer,
  type PendingCartTarget,
  undoPendingCartDelta,
} from "./_pendingCartRoute";
import { randomUUID } from "@/lib/randomUUID";
import { safeLocalStorage } from "@/lib/safeStorage";

/** Thumbnail that hides itself when the source fails to load. */
function FailsafeImage({
  src,
  alt,
  wrapperClassName,
}: {
  src: string;
  alt: string;
  wrapperClassName: string;
}) {
  const [error, setError] = useState(false);
  if (error) return null;
  return (
    <div className={wrapperClassName}>
      <Image
        src={src}
        alt={alt}
        width={48}
        height={48}
        className="h-full w-full object-cover"
        onError={() => setError(true)}
      />
    </div>
  );
}

const slugifyCategoryName = (name: string, index: number) => {
  const base = (name || "")
    .toLowerCase()
    .normalize("NFKD")
    // Strip combining diacritical marks (U+0300–U+036F).
    .replace(/[̀-ͯ]/g, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/(^-|-$)/g, "");
  return base || `category-${index}`;
};

// Matches the public guest table payload (buildPublicGuestTableResponse).
interface Table {
  table_code: string;
  name: string;
  capacity: number;
  is_active: boolean;
}

interface TableData {
  table: Table;
  business: Business;
  menu: {
    categories: string;
    item_orderability?: Record<string, Orderability>;
  };
  categories: MenuCategory[];
  offers?: Offer[];
  bundles?: Bundle[];
}

// Cart storage expiry
const CART_EXPIRY_MS = 60 * 60 * 1000; // 1 hour in milliseconds

/** Height of the fixed order lines and cart bar above the navigation. */
const ORDER_BAR_CSS_VAR = "--guest-order-bar-height";

// Internal component that uses the hook
function GuestMenuPageContent() {
  const { t, setBusinessId, currentLanguage } = useGuestTranslation();
  const moneyLocale = normalizeGuestLocale(currentLanguage);
  const params = useParams();
  const tableCode = getRouteParam(params, "tableCode");

  const [tableData, setTableData] = useState<TableData | null>(null);
  /** Distinguishes network/5xx load failures from true "table not found". */
  const [tableLoadError, setTableLoadError] = useState<
    "not_found" | "network" | null
  >(null);
  const [currentBill, setCurrentBill] = useState<BillWithItemsResponse | null>(
    null,
  );
  const [loading, setLoading] = useState(true);
  const [cart, setCart] = useState<CartItem[]>([]);
  const [showCart, setShowCart] = useState(false);
  /** Dishes in the cart whose price changed, by name, with the new price. */
  const [priceChanges, setPriceChanges] = useState<Record<string, number>>({});
  const [appliedPromo, setAppliedPromo] = useState<PromoOffer | null>(null);
  // Fiscal identity (AFIP/ARCA, T22) captured in the cart and persisted to the
  // bill after creation. A ref mirrors the latest valid value so the create
  // callback can read it without widening its dependency list.
  const fiscalIdentityRef = useRef<{
    value: FiscalIdentityValue;
    valid: boolean;
  }>({ value: emptyFiscalIdentity(), valid: true });

  // Cart storage key
  const CART_STORAGE_KEY = useMemo(
    () => `payverge_cart_${tableCode}`,
    [tableCode],
  );
  // The cart-restore effect re-runs on menu load and every language change (it
  // depends on menuItemLookup/t) to reconcile 86'd items — but its toasts must
  // fire at most once, not on every re-run.
  const cartRestoredToastRef = useRef(false);
  const cartRemovedToastRef = useRef(false);
  const cartRestoreStartedRef = useRef<string | null>(null);
  // Bumped on successful Place Order so a stale save/restore cannot revive the
  // pre-submit cart while the bill badge already shows the new check (#76).
  const cartEpochRef = useRef(0);
  const bundleAddLockRef = useRef(false);
  const [addedBundleId, setAddedBundleId] = useState<number | string | null>(
    null,
  );
  const [menuActionStatus, setMenuActionStatus] = useState("");
  const [cartRestoreReadyTable, setCartRestoreReadyTable] = useState("");
  const [menuLocaleReadyFor, setMenuLocaleReadyFor] = useState("");
  const translationGenerationRef = useRef(0);

  const [translatedCategories, setTranslatedCategories] = useState<
    MenuCategory[]
  >([]);

  useEffect(() => {
    translationGenerationRef.current += 1;
    cartRestoreStartedRef.current = null;
    cartRestoredToastRef.current = false;
    cartRemovedToastRef.current = false;
    setCartRestoreReadyTable("");
    setMenuLocaleReadyFor("");
    setTableData(null);
    setTranslatedCategories([]);
    setSelectedLanguage("");
    setBusinessDefaultLanguage("");
    setAvailableOffers([]);
    setAvailableBundles([]);
    setItemOrderability({});
    setCurrentBill(null);
    setCart([]);
    setPriceChanges({});
    setBillLookedFor(false);
    askedLanguageRef.current = "";
    shownLanguageRef.current = "";
  }, [tableCode]);

  const effectiveCategories = useMemo(
    () =>
      translatedCategories.length > 0
        ? translatedCategories
        : tableData?.categories || [],
    [translatedCategories, tableData?.categories],
  );

  const menuItemLookup = useMemo(() => {
    const byName = new Map<
      string,
      { id?: string; category: string; price: number; isAvailable: boolean }
    >();
    const byId = new Map<
      string,
      {
        name: string;
        category: string;
        price: number;
        isAvailable: boolean;
        inventoryStatus?: string;
        dietary_tags?: string[];
        allergens?: string[];
        options?: MenuItemOption[];
      }
    >();
    effectiveCategories.forEach((category) => {
      category.items?.forEach((item) => {
        byName.set(item.name.toLowerCase(), {
          id: item.id,
          category: category.name,
          price: item.price || 0,
          isAvailable:
            item.is_available !== false &&
            item.inventory_status !== "out_of_stock",
        });
        if (item.id) {
          byId.set(item.id, {
            name: item.name,
            category: category.name,
            price: item.price || 0,
            isAvailable:
              item.is_available !== false &&
              item.inventory_status !== "out_of_stock",
            // Sticky 86 flag — survives the after-hours business_closed remap
            // in the orderability map, so labels can keep 86 saying 86 (#822).
            inventoryStatus: item.inventory_status,
            // The bundle filter checks every component.
            dietary_tags: item.dietary_tags,
            allergens: item.allergens,
            options: item.options,
          });
        }
      });
    });
    return { byName, byId };
  }, [effectiveCategories]);

  // Load cart from localStorage on mount
  useEffect(() => {
    if (
      !tableData ||
      canonicalPendingCartTableCode(tableData.table.table_code) !==
        canonicalPendingCartTableCode(tableCode) ||
      cartRestoreStartedRef.current === tableCode
    ) {
      return;
    }
    cartRestoreStartedRef.current = tableCode;
    try {
      const storedData = localStorage.getItem(CART_STORAGE_KEY);
      if (storedData) {
        const parsedData: StoredCart = JSON.parse(storedData);
        const now = Date.now();

        // Older entries (or a corrupted localStorage write from a third-party
        // ext) could have `items: null` — restoring that as the cart blew up
        // `cart.reduce(...)` downstream and surfaced as "Cannot read
        // properties of null (reading 'reduce')" in ShopErrorBoundary. Coerce
        // to a fresh array if the shape is wrong.
        const restoredItems = Array.isArray(parsedData.items)
          ? parsedData.items
              // G-14: drop corrupt lines (missing name, non-numeric price/qty).
              .filter(
                (item: unknown) =>
                  item &&
                  typeof (item as CartItem).name === "string" &&
                  typeof (item as CartItem).price === "number" &&
                  !isNaN((item as CartItem).price) &&
                  typeof (item as CartItem).quantity === "number" &&
                  !isNaN((item as CartItem).quantity) &&
                  (item as CartItem).quantity > 0,
              )
              // G-4: drop 86'd menu items that were available an hour ago
              // but have since been marked unavailable.
              .filter((item: CartItem) => {
                if (item.itemType !== "menu_item") return true;
                const entry =
                  (item.menuItemId
                    ? menuItemLookup.byId.get(item.menuItemId)
                    : undefined) ||
                  menuItemLookup.byName.get(item.name.toLowerCase());
                return !entry || entry.isAvailable !== false;
              })
          : [];

        // G-4/G-14: surface a toast naming items that were dropped
        // (corrupt or 86'd), so the diner isn't surprised by a
        // shorter cart than before.
        const rawItems = Array.isArray(parsedData.items)
          ? parsedData.items
          : [];
        if (rawItems.length > 0 && restoredItems.length < rawItems.length) {
          const restoredNames = new Set(
            restoredItems.map((i: { name: string }) => i.name),
          );
          const removedNames = [
            ...new Set(
              rawItems
                .filter((i: { name: string }) => !restoredNames.has(i.name))
                .map((i: { name: string }) => i.name),
            ),
          ];
          if (removedNames.length > 0 && !cartRemovedToastRef.current) {
            cartRemovedToastRef.current = true;
            toast.error(
              `${t("menu.cartItemsRemovedUnavailable")} (${removedNames.join(", ")})`,
              { duration: 6000 },
            );
          }
        }

        // Check if cart is expired (older than 1 hour)
        if (
          now - parsedData.timestamp < CART_EXPIRY_MS &&
          parsedData.tableCode === tableCode
        ) {
          setCart(restoredItems);
          // Tell the diner we restored something so a non-empty cart
          // total in the bottom bar doesn't look mysterious. We don't
          // ask for consent — they were on the same table within the
          // hour, so resuming is the right default — but we surface
          // a small toast with a "Clear cart" undo affordance.
          const itemCount = restoredItems.reduce(
            (sum, item) => sum + (item.quantity || 0),
            0,
          );
          if (itemCount > 0 && !cartRestoredToastRef.current) {
            cartRestoredToastRef.current = true;
            toast(
              (tToast) => (
                <span className="flex items-center gap-3">
                  <span>
                    {itemCount === 1
                      ? t("menu.cartRestoredOne")
                      : t("menu.cartRestoredMany", { count: itemCount })}
                  </span>
                  <button
                    type="button"
                    onClick={() => {
                      setCart([]);
                      localStorage.removeItem(CART_STORAGE_KEY);
                      toast.dismiss(tToast.id);
                    }}
                    className="font-semibold text-brand-dark hover:underline"
                  >
                    {t("common.clear")}
                  </button>
                </span>
              ),
              { duration: 5000 },
            );
          }
        } else {
          // Cart expired, clear it
          localStorage.removeItem(CART_STORAGE_KEY);
        }
      }
    } catch (error) {
      console.error("Error loading cart from localStorage:", error);
      safeLocalStorage.removeItem(CART_STORAGE_KEY);
    } finally {
      setCartRestoreReadyTable(tableCode);
    }
  }, [tableCode, CART_STORAGE_KEY, t, menuItemLookup, tableData]);

  // Save cart to localStorage whenever it changes
  useEffect(() => {
    if (cartRestoreReadyTable !== tableCode) return;
    const epochAtSchedule = cartEpochRef.current;
    const snapshot = cart;
    // Defer so a Place Order clearCart() epoch bump can cancel this write
    // before it revives the pre-submit cart (issue 76).
    const persist = () => {
      if (epochAtSchedule !== cartEpochRef.current) return;
      try {
        if (snapshot.length > 0) {
          const dataToStore: StoredCart = {
            items: snapshot,
            timestamp: Date.now(),
            tableCode: tableCode,
          };
          localStorage.setItem(CART_STORAGE_KEY, JSON.stringify(dataToStore));
        } else {
          localStorage.removeItem(CART_STORAGE_KEY);
        }
      } catch (error) {
        console.error("Error saving cart to localStorage:", error);
      }
    };
    const handle = window.setTimeout(persist, 0);
    return () => window.clearTimeout(handle);
  }, [cart, tableCode, CART_STORAGE_KEY, cartRestoreReadyTable]);

  // Currency settings
  const [businessCurrencies, setBusinessCurrencies] = useState({
    default_currency: "USD",
    display_currency: "USD",
  });
  // G-10: exchange rate from default_currency to display_currency. Cached
  // after the first successful fetch, set to 1 when currencies match. When
  // the fetch fails we format the unconverted amount in default_currency
  // (same fallback as CurrencyPrice — don't mislabel the magnitude).
  const [displayRate, setDisplayRate] = useState<number>(1);
  const [rateFailed, setRateFailed] = useState(false);
  // The language the menu data was authored in. When the saved guest
  // language matches this we can skip the translated-menu fetch entirely.
  const [businessDefaultLanguage, setBusinessDefaultLanguage] =
    useState<string>("");
  const [orderLoading, setOrderLoading] = useState(false);
  const [selectedLanguage, setSelectedLanguage] = useState<string>("");
  const [availableOffers, setAvailableOffers] = useState<Offer[]>([]);
  const [availableBundles, setAvailableBundles] = useState<Bundle[]>([]);
  const [assistantSlot, setAssistantSlot] = useState<HTMLDivElement | null>(
    null,
  );
  const [itemOrderability, setItemOrderability] = useState<
    Record<string, Orderability>
  >({});
  // Goes up on every live event of the table, so the order strip looks again.
  const [orderRevision, setOrderRevision] = useState(0);
  const [streamConnected, setStreamConnected] = useState(false);
  const followedBillToken = useFollowedGuestBill(
    tableCode,
    currentBill?.bill?.public_token,
    !loading,
  );
  const {
    rows: orderRows,
    dismiss: dismissOrderRow,
    showSent: showSentOrder,
  } = useGuestOrderStatus({
    billToken: followedBillToken,
    revision: orderRevision,
    streamConnected,
  });
  // G-3: ONE submission ref for both submit paths. The key is derived from
  // the cart signature (see buildCartSignature) and survives the
  // create-bill → add-items path switch; it is cleared on confirmed success
  // (inside submitCartAsOrder) and when the guest empties the cart.
  const orderSubmissionRef = useRef<OrderSubmission | null>(null);

  // The key belongs to the cart it was sent with. Once the guest empties that
  // cart, by whatever control, the same dishes added again are a new order: with
  // the old key the server would replay the first order and the kitchen would get
  // nothing. The empty cart before the restore must not count, since the key has
  // to survive a reload.
  const filledCartTableRef = useRef("");
  useEffect(() => {
    if (cartRestoreReadyTable !== tableCode) {
      filledCartTableRef.current = "";
      return;
    }
    if (cart.length > 0) {
      filledCartTableRef.current = tableCode;
      return;
    }
    if (filledCartTableRef.current !== tableCode) return;
    filledCartTableRef.current = "";
    orderSubmissionRef.current = abandonOrderSubmission(
      tableCode,
      orderSubmissionRef.current,
      CART_EXPIRY_MS,
    );
  }, [cart, cartRestoreReadyTable, tableCode]);

  // Filter and search states
  const [searchQuery, setSearchQuery] = useState<string>("");
  const activeSearch = normalizeGuestSearch(searchQuery);
  /** RV-4: collapse brand strip on scroll to reclaim viewport. */
  const [chromeCompact, setChromeCompact] = useState(false);
  /** With large text the header would fill the screen: let it scroll away. */
  const [chromeTooTall, setChromeTooTall] = useState(false);
  const chromeObserver = useRef<ResizeObserver | null>(null);
  const orderBarRef = usePublishedHeight(ORDER_BAR_CSS_VAR);
  const chromeRef = useCallback((chrome: HTMLDivElement | null) => {
    chromeObserver.current?.disconnect();
    chromeObserver.current = null;
    if (!chrome || typeof ResizeObserver === "undefined") return;
    chromeObserver.current = new ResizeObserver(() => {
      // An open filter panel is tall only until the guest closes it.
      if (chrome.querySelector(`#${GUEST_MENU_FILTERS_PANEL_ID}`)) return;
      setChromeTooTall(chrome.offsetHeight > window.innerHeight / 3);
    });
    chromeObserver.current.observe(chrome);
  }, []);

  useEffect(() => {
    const onScroll = () => {
      setChromeCompact(window.scrollY > 16);
    };
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);
  const [selectedFilters, setSelectedFilters] = useState<Set<string>>(
    new Set(),
  );
  const [activeCategory, setActiveCategory] = useState<number>(0);
  const [showFilters, setShowFilters] = useState(false);

  // View mode states
  type ViewMode = "detailed" | "compact" | "grid" | "category-tabs";
  const [viewMode, setViewMode] = useState<ViewMode>("detailed");

  // Guards against stale parallel responses resolving after the effect has
  // re-run (e.g. user switches tables quickly). Full request cancellation
  // would need AbortSignal wired through the API layer.
  const loadGenerationRef = useRef(0);
  const loadTableDataRef = useRef<() => void>(() => {});
  // Reads of the bill can overtake each other: an answer is shown only when no
  // later question was answered before it.
  const billReadsRef = useRef({ asked: 0, answered: 0 });
  const askForBill = useCallback(() => {
    const read = ++billReadsRef.current.asked;
    return () => {
      if (read < billReadsRef.current.answered) return false;
      billReadsRef.current.answered = read;
      return true;
    };
  }, []);
  // Language the dishes in tableData came in.
  const tableLanguageRef = useRef("");
  // Language last asked for, whichever read asked: the same one is not read
  // again. Empty when that read failed.
  const askedLanguageRef = useRef("");
  // Language of the dishes on screen.
  const shownLanguageRef = useRef("");
  const tableDataRef = useRef(tableData);
  tableDataRef.current = tableData;
  // The first look for a bill has ended, with whatever answer.
  const [billLookedFor, setBillLookedFor] = useState(false);
  const {
    secondsLeft: busySecondsLeft,
    noteFailure: noteLoadFailure,
    noteSuccess: noteLoadSuccess,
  } = useRateLimitRetry(() => loadTableDataRef.current());

  const loadTableData = useCallback(
    async (opts?: { silent?: boolean }) => {
      const generation = ++loadGenerationRef.current;
      const isStillActive = () => loadGenerationRef.current === generation;
      const silent = Boolean(opts?.silent);
      askedLanguageRef.current = currentLanguage;
      const showTable = (tableValue: TableData) => {
        setTableData(tableValue);
        setTableLoadError(null);
        setAvailableOffers((tableValue.offers || []).filter((o) => !o.code));
        setAvailableBundles(tableValue.bundles || []);
        setItemOrderability(tableValue.menu?.item_orderability || {});

        // Set business ID for translation provider
        if (tableValue?.business?.id) {
          setBusinessId(tableValue.business.id);
        }
      };

      // Full-page skeleton only on the first paint. A silent refresh after Place
      // Order must not unmount cart/success chrome (issue 76).
      if (!silent) {
        setLoading(true);
        setMenuLocaleReadyFor("");
        setTableLoadError(null);
      }
      try {
        const isLatestBill = askForBill();
        // Table/menu is essential. Bill and business must not hold the
        // "Loading menu…" gate if they hang or 404 (#420).
        const loaded = await loadGuestMenuDependencies({
          table: () => getTableByCode(tableCode, currentLanguage),
          bill: () => getOpenBillByTableCode(tableCode),
          business: () => getBusinessByTableCode(tableCode, { recent: true }),
          timeoutMs: MENU_DEPENDENCY_TIMEOUT_MS,
        });

        if (!isStillActive()) return;

        const tableResponse = loaded.table;
        // A fulfilled settlement is not proof the table exists — a 200 with a
        // lost body resolves with no `table`. Only a classified outcome may
        // decide what the diner is told (issue 682).
        const tableOutcome = resolveGuestTableSettlement(tableResponse);
        if (tableOutcome.kind === "ready") {
          const tableValue = tableOutcome.value;
          tableLanguageRef.current = currentLanguage;
          showTable(tableValue);
          rememberTable(tableCode, currentLanguage, tableValue);
          noteLoadSuccess();
          // Dishes are on screen already, perhaps older ones, or in another
          // language, kept while the server was busy: these replace them.
          if (shownLanguageRef.current) {
            shownLanguageRef.current = currentLanguage;
            setTranslatedCategories(tableValue.categories);
          }
          if (!silent) setLoading(false);
        } else if (
          tableResponse.status === "rejected" &&
          isRefusedRead(tableResponse.reason) &&
          (tableDataRef.current || recallTable(tableCode, currentLanguage))
        ) {
          // The server asked this phone to wait. The guest keeps the menu they
          // had, here or on the page before, and it loads again by itself.
          if (!tableDataRef.current) {
            tableLanguageRef.current = currentLanguage;
            showTable(recallTable(tableCode, currentLanguage)!);
          }
          noteLoadFailure(tableResponse.reason);
          setLoading(false);
        } else {
          console.error(
            "Error loading table data:",
            tableResponse.status === "rejected"
              ? tableResponse.reason
              : `empty table payload for ${tableCode}`,
          );
          if (!silent) {
            setTableData(null);
            // True missing table → not_found; timeouts/5xx/offline/empty body →
            // network, so guests are never told their QR is wrong on an
            // unproven miss.
            setTableLoadError(tableOutcome.error);
            noteLoadFailure(
              tableResponse.status === "rejected" ? tableResponse.reason : null,
            );
            setLoading(false);
          } else {
            // The dishes on screen may be old ones, kept while the server was
            // busy. Another failure must not leave them there for good.
            noteLoadFailure(
              tableResponse.status === "rejected" ? tableResponse.reason : null,
              { keepRetrying: tableOutcome.error !== "not_found" },
            );
          }
        }

        const { bill: billResponse, business: businessResponse } =
          await loaded.rest;
        if (!isStillActive()) return;

        // Set business currency settings from the business response
        if (businessResponse.status === "fulfilled") {
          if (businessResponse.value.business) {
            setBusinessCurrencies({
              default_currency:
                businessResponse.value.business.default_currency || "USD", // Prices are stored in this currency (USD)
              display_currency:
                businessResponse.value.business.display_currency || "USD", // Show prices in this currency (AED)
            });
            if (businessResponse.value.business.default_language) {
              setBusinessDefaultLanguage(
                businessResponse.value.business.default_language,
              );
            }
          }
        } else {
          console.error(
            "Error loading business data:",
            businessResponse.reason,
          );
        }

        if (billResponse.status === "fulfilled") {
          if (!isLatestBill()) return;
          // No-active-bill now resolves to { bill: null } (H3) — coerce to a
          // falsy currentBill so downstream `!!currentBill` checks stay honest.
          setCurrentBill(billResponse.value.bill ? billResponse.value : null);
          rememberOpenBill(tableCode, billResponse.value);
        } else if (isRefusedRead(billResponse.reason)) {
          setCurrentBill((shown) => shown ?? recallOpenBill(tableCode));
          if (tableOutcome.kind === "ready") {
            noteLoadFailure(billResponse.reason);
          }
        }
        // A failed refresh says nothing about the bill: keep the one on screen.
        // A table change resets it in the effect above.
      } catch (error) {
        if (!isStillActive()) return;
        console.error("Error loading data:", error);
      } finally {
        if (isStillActive()) {
          setBillLookedFor(true);
          if (!silent) setLoading(false);
        }
      }
    },
    [
      tableCode,
      setBusinessId,
      currentLanguage,
      askForBill,
      noteLoadFailure,
      noteLoadSuccess,
    ],
  );
  loadTableDataRef.current = () =>
    void loadTableData({ silent: tableDataRef.current !== null });

  // G-10: prefetch the exchange rate so filter thresholds (Under/Over)
  // convert the amount from the business's default pricing currency to
  // whatever the guest sees. Falls back to default-currency formatting
  // (same contract as CurrencyPrice — don't mislabel the magnitude).
  useEffect(() => {
    let cancelled = false;
    const { default_currency, display_currency } = businessCurrencies;
    if (default_currency === display_currency) {
      setDisplayRate(1);
      setRateFailed(false);
      return;
    }
    const loadRate = async () => {
      try {
        const result = await convertAmount(
          1,
          default_currency,
          display_currency,
        );
        if (!cancelled) {
          setDisplayRate(result.converted_amount);
          setRateFailed(false);
        }
      } catch {
        if (!cancelled) setRateFailed(true);
      }
    };
    loadRate();
    return () => {
      cancelled = true;
    };
  }, [
    businessCurrencies,
    businessCurrencies.default_currency,
    businessCurrencies.display_currency,
  ]);

  const loadTranslatedMenu = useCallback(
    async (languageCode: string) => {
      const generation = ++translationGenerationRef.current;
      const requestedTable = tableCode;
      askedLanguageRef.current = languageCode;
      setMenuLocaleReadyFor("");
      try {
        const menuData = await getMenuByTableCode(tableCode, languageCode);
        if (translationGenerationRef.current !== generation) return;

        // Use translated categories if available, otherwise fall back to original
        const categories = menuData.parsed_categories || menuData.categories;

        setTranslatedCategories(categories || []);
        shownLanguageRef.current = languageCode;
        if (menuData.offers) {
          setAvailableOffers(menuData.offers.filter((o: Offer) => !o.code));
        }
        if (menuData.bundles) {
          setAvailableBundles(menuData.bundles);
        }
        if (menuData.menu?.item_orderability) {
          setItemOrderability(menuData.menu.item_orderability);
        }
      } catch (error) {
        if (translationGenerationRef.current !== generation) return;
        askedLanguageRef.current = "";
        if (tableData?.categories) {
          setTranslatedCategories(tableData.categories);
          shownLanguageRef.current = tableLanguageRef.current;
        }
      } finally {
        if (translationGenerationRef.current === generation) {
          setMenuLocaleReadyFor(
            `${canonicalPendingCartTableCode(requestedTable) ?? ""}:${languageCode}`,
          );
        }
      }
    },
    [tableCode, tableData?.categories],
  );

  const handleLanguageChange = useCallback(
    (languageCode: string) => {
      setSelectedLanguage(languageCode);
      loadTranslatedMenu(languageCode);
    },
    [loadTranslatedMenu],
  );

  // Initialize language and menu data when table data loads
  useEffect(() => {
    if (tableData?.business?.id && tableData?.categories) {
      const preferredLanguage = resolveGuestMenuLanguage({
        currentLanguage,
        saved:
          safeLocalStorage.getItem(`guest-language-${tableData.business.id}`) ??
          readGuestLocaleCookie(),
        businessDefault: businessDefaultLanguage,
      });

      if (preferredLanguage && !selectedLanguage) {
        setSelectedLanguage(preferredLanguage);
        // The table read already asked for the guest's language, so a second
        // read of the same menu would only spend the table's request budget.
        if (preferredLanguage !== tableLanguageRef.current) {
          loadTranslatedMenu(preferredLanguage);
        } else {
          setTranslatedCategories(tableData.categories);
          shownLanguageRef.current = preferredLanguage;
          setMenuLocaleReadyFor(
            `${canonicalPendingCartTableCode(tableCode) ?? ""}:${preferredLanguage}`,
          );
        }
      }
    }
  }, [
    tableData?.business?.id,
    tableData?.categories,
    selectedLanguage,
    loadTranslatedMenu,
    businessDefaultLanguage,
    currentLanguage,
    tableCode,
  ]);

  // Re-translate the menu when the guest language changes. Follow the live
  // provider locale (URL / picker) so a later es-AR pick is actually fetched
  // even if `guestLanguageChange` fired before businessId was attached.
  useEffect(() => {
    // The first language is the effect above's: it may need no request at all.
    if (!tableData?.categories || !selectedLanguage) return;
    const next = nextGuestMenuLanguage(currentLanguage, selectedLanguage);
    if (!next) return;
    handleLanguageChange(next);
  }, [
    currentLanguage,
    selectedLanguage,
    tableData?.categories,
    handleLanguageChange,
  ]);

  useEffect(() => {
    const handleGuestLanguageChange = (event: CustomEvent) => {
      const { language, businessId } = event.detail;
      if (businessId != null && businessId !== tableData?.business?.id) {
        return;
      }
      // The language selector announces the language it starts with. The table
      // read already asked for that one.
      if (language === askedLanguageRef.current) return;
      handleLanguageChange(language);
    };

    window.addEventListener(
      "guestLanguageChange",
      handleGuestLanguageChange as EventListener,
    );

    return () => {
      window.removeEventListener(
        "guestLanguageChange",
        handleGuestLanguageChange as EventListener,
      );
    };
  }, [handleLanguageChange, tableData?.business?.id]);

  // Filter functions

  const availableFilters = useMemo(
    () =>
      menuFiltersFor(
        translatedCategories.flatMap((category) => category.items ?? []),
      ),
    [translatedCategories],
  );
  const hasFilters =
    availableFilters.diets.length > 0 || availableFilters.allergens.length > 0;

  const originalTexts = useOriginalMenuTexts({
    active:
      Boolean(activeSearch && businessDefaultLanguage && selectedLanguage) &&
      selectedLanguage !== businessDefaultLanguage,
    scope: tableCode,
    load: async () => {
      const original = await getMenuByTableCode(
        tableCode,
        businessDefaultLanguage,
      );
      return {
        categories: original.parsed_categories || original.categories,
        bundles: original.bundles,
      };
    },
  });

  const matchesSearch = useCallback(
    (id: string | undefined, name?: string, description?: string) =>
      [
        name,
        description,
        ...((id ? originalTexts?.get(id) : undefined) ?? []),
      ].some((text) => guestTextMatchesSearch(text, activeSearch)),
    [activeSearch, originalTexts],
  );

  const filteredCategories = useMemo(
    () =>
      translatedCategories
        .map((category) => ({
          ...category,
          items:
            category.items?.filter(
              (item) =>
                matchesSearch(item.id, item.name, item.description) &&
                dishMatchesFilters(item, selectedFilters),
            ) || [],
        }))
        // A heading and a chip with nothing under them only cost a tap.
        .filter((category) => category.items.length > 0),
    [translatedCategories, matchesSearch, selectedFilters],
  );

  const toggleFilter = (filter: string) => {
    setSelectedFilters((prev) => {
      const newSet = new Set(prev);
      if (newSet.has(filter)) {
        newSet.delete(filter);
      } else {
        newSet.add(filter);
      }
      return newSet;
    });
  };

  const clearAllFilters = () => {
    setSearchQuery("");
    setSelectedFilters(new Set());
  };

  // Convert default→display before labeling, matching CurrencyPrice / nav.
  const fmtCurrency = (amount: number) =>
    formatConvertedGuestCurrency(
      amount,
      businessCurrencies.default_currency,
      businessCurrencies.display_currency,
      currentLanguage,
      rateFailed ? null : displayRate,
    );

  const getFilterLabel = (filter: string) => {
    const allergenId = allergenOfFilter(filter);
    if (allergenId !== null) {
      const allergen = ALLERGENS.find(({ id }) => id === allergenId);
      return allergen ? t(`menu.${allergen.name}`) : allergenId;
    }
    switch (filter) {
      case "vegetarian":
        return t("menu.filters.vegetarian");
      case "vegan":
        return t("menu.filters.vegan");
      case "gluten-free":
        return t("menu.filters.glutenFree");
      case "dairy-free":
        return t("menu.filters.dairyFree");
      case "nut-free":
        return t("menu.filters.nutFree");
      default:
        return filter;
    }
  };

  const parseBundleItems = useCallback((bundle: Bundle): BundleItemRef[] => {
    if (!bundle.items) return [];
    if (Array.isArray(bundle.items)) return bundle.items;
    try {
      const parsed = JSON.parse(bundle.items);
      if (Array.isArray(parsed)) {
        if (typeof parsed[0] === "string") {
          return parsed.map((id: string) => ({
            menu_item_id: id,
            quantity: 1,
          }));
        }
        return parsed.map((item: any) => ({
          menu_item_id: item.menu_item_id || item.id || "",
          name: item.name,
          quantity: item.quantity || 1,
        }));
      }
    } catch {
      return [];
    }
    return [];
  }, []);

  const getBundleRegularTotal = useCallback(
    (bundle: Bundle) => {
      const refs = parseBundleItems(bundle);
      return refs.reduce((sum, ref) => {
        const resolved = menuItemLookup.byId.get(ref.menu_item_id);
        const unitPrice = resolved?.price || 0;
        return sum + unitPrice * (ref.quantity || 1);
      }, 0);
    },
    [menuItemLookup, parseBundleItems],
  );

  const promotionCatalog = useMemo(
    () => ({
      categories: effectiveCategories,
      orderability: itemOrderability,
      bundles: availableBundles,
    }),
    [effectiveCategories, itemOrderability, availableBundles],
  );

  // Hide item/bundle-targeted promotions whose target cannot be sold (issue 345).
  const sellableOffers = useMemo(
    () => filterGuestSellableOffers(availableOffers, promotionCatalog),
    [availableOffers, promotionCatalog],
  );
  const sellableBundles = useMemo(
    () => filterGuestSellableBundles(availableBundles, promotionCatalog),
    [availableBundles, promotionCatalog],
  );

  const filteredBundles = useMemo(
    () =>
      sellableBundles.filter((bundle) => {
        const refs = parseBundleItems(bundle);
        const dishes = refs.map((ref) => menuItemLookup.byId.get(ref.menu_item_id));
        return (
          (matchesSearch(
            `bundle:${bundle.id}`,
            bundle.name,
            bundle.description,
          ) ||
            refs.some((ref, index) =>
              matchesSearch(
                ref.menu_item_id,
                ref.name || dishes[index]?.name,
              ),
            )) &&
          bundleMatchesFilters(dishes, selectedFilters)
        );
      }),
    [
      sellableBundles,
      matchesSearch,
      selectedFilters,
      menuItemLookup,
      parseBundleItems,
    ],
  );

  const filteredOffers = useMemo(() => {
    return filterGuestMerchOffers(sellableOffers, activeSearch);
  }, [sellableOffers, activeSearch]);

  // Bundles are surfaced only in the curated "Active Offers + Bundles" strip
  // at the top of the menu page (see the `availableOffers.length > 0 ||
  // availableBundles.length > 0` section below). They are NOT injected as a
  // synthetic top-level category here — doing so duplicated the bundle cards
  // both at the top of the page and again inside the categories grid.
  const menuDisplayCategories = useMemo(() => {
    return filteredCategories.map((category) => ({
      ...category,
      items: (category.items || []).map((item) => ({
        ...item,
        item_type: "menu_item" as const,
        menu_item_id: item.id || item.name,
        promotion_offers: sellableOffers.filter((offer) =>
          offerMatchesMenuItem(offer, item, category),
        ),
      })),
    }));
  }, [filteredCategories, sellableOffers]);

  useKeepScroll(
    `payverge_menu_scroll_${tableCode}`,
    !loading && menuDisplayCategories.length > 0,
  );

  useEffect(() => {
    if (activeCategory >= menuDisplayCategories.length) {
      setActiveCategory(0);
    }
  }, [activeCategory, menuDisplayCategories.length]);

  // Scroll detection for active category.
  //
  // The previous implementation ran a `scroll`-event handler that called
  // `querySelectorAll` + read `offsetTop` on every category heading on EVERY
  // scroll tick — a forced synchronous reflow per event that thrashed layout on
  // long menus. We replace it with an IntersectionObserver keyed off the same
  // `[id^="category-"]` heading elements: the browser reports intersection
  // asynchronously off the main scroll path, so there is no per-scroll reflow.
  //
  // `rootMargin`'s negative top inset (matching the ~200px sticky-header offset
  // the old handler added to `scrollY`) shifts the "trip line" down to just
  // below the sticky header, so the active category flips exactly when a heading
  // crosses under the header — preserving the original UX. We track the set of
  // currently-intersecting sections and pick the topmost (smallest index); when
  // nothing is intersecting we keep whichever heading was last scrolled past.
  useEffect(() => {
    if (typeof IntersectionObserver === "undefined") return;

    // RV-4: keep in sync with GUEST_MENU_HEADER_OFFSET_PX (collapsed chrome).
    const HEADER_OFFSET = GUEST_MENU_HEADER_OFFSET_PX;
    const intersecting = new Set<number>();
    let lastPassed = 0;

    const indexOf = (el: Element): number => {
      const id = el.id || "";
      const raw = id.slice("category-".length);
      const parsed = Number.parseInt(raw, 10);
      return Number.isNaN(parsed) ? 0 : parsed;
    };

    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          const idx = indexOf(entry.target);
          if (entry.isIntersecting) {
            intersecting.add(idx);
            lastPassed = idx;
          } else {
            intersecting.delete(idx);
          }
        }
        // Topmost section still crossing the trip line wins; if the viewport
        // sits between headings (none intersecting) keep the last one passed.
        const next =
          intersecting.size > 0 ? Math.min(...intersecting) : lastPassed;
        setActiveCategory(next);
      },
      {
        // Shrink the viewport from the top by the header offset and leave a
        // slim active band just beneath it (bottom inset keeps only the
        // heading nearest the header "active" rather than every visible one).
        rootMargin: `-${HEADER_OFFSET}px 0px -70% 0px`,
        threshold: 0,
      },
    );

    const elements = Array.from(
      document.querySelectorAll<HTMLElement>('[id^="category-"]'),
    );
    elements.forEach((el) => observer.observe(el));

    return () => observer.disconnect();
    // Re-observe whenever the rendered category set changes (search/filter
    // toggles add/remove heading nodes) so the observer never tracks stale DOM.
  }, [menuDisplayCategories]);

  // Memoize business data to prevent unnecessary re-renders
  const businessData = useMemo(
    () => tableData?.business,
    [tableData?.business],
  );

  // Hours closed from orderability; kitchen toggle is separate for banner priority.
  const isBusinessClosed = useMemo(
    () => isBusinessClosedFromOrderability(itemOrderability),
    [itemOrderability],
  );
  const kitchenOrdersOn = Boolean(
    businessData?.kitchen_enabled && businessData?.orders_enabled,
  );
  // Compose closed hours so cart / add / AI order mode stay off after hours.
  // Bill payment is never gated on this flag.
  const isOrderingEnabled = useMemo(
    () =>
      isGuestOrderingEnabled({
        kitchenEnabled: businessData?.kitchen_enabled,
        ordersEnabled: businessData?.orders_enabled,
        businessClosed: isBusinessClosed,
      }),
    [
      businessData?.kitchen_enabled,
      businessData?.orders_enabled,
      isBusinessClosed,
    ],
  );

  const showOrderingDisabledToast = useCallback(() => {
    toast.error(t("menu.orderingDisabled"));
  }, [t]);

  const addToCart = useCallback(
    (
      itemName: string,
      price: number,
      quantity: number = 1,
      specialRequests?: string,
      addOns?: Array<{ id?: string; name: string; price: number }>,
      metadata?: {
        itemType?: "menu_item" | "bundle" | "bundle_item" | "discount";
        menuItemId?: string;
        bundleId?: number;
        parentBundleId?: number;
        sourceOfferId?: number;
        choices?: BundleChoice[];
      },
    ) => {
      if (!isOrderingEnabled) {
        showOrderingDisabledToast();
        return false;
      }

      // G-4: refuse to add an 86'd item to the cart.
      const menuEntry =
        (metadata?.menuItemId
          ? menuItemLookup.byId.get(metadata.menuItemId)
          : undefined) || menuItemLookup.byName.get(itemName.toLowerCase());
      if (menuEntry && menuEntry.isAvailable === false) {
        toast.error(t("menu.orderErrorItemUnavailable", { name: itemName }));
        return false;
      }
      const decision = metadata?.menuItemId
        ? itemOrderability[metadata.menuItemId]
        : undefined;
      if (decision && !decision.orderable) {
        // #822: name the real reason — closed hours are not an 86.
        toast.error(
          decision.state === "business_closed"
            ? t("menu.businessClosed")
            : decision.state === "ordering_disabled"
              ? t("menu.orderingDisabled")
              : t("menu.orderErrorItemUnavailable", { name: itemName }),
        );
        return false;
      }

      // The menu and addFromElsewhere open such a dish before it gets here.
      const notChosen = metadata?.bundleId
        ? []
        : requiredOptionsNotInCart(
            menuItemLookup.byId.get(metadata?.menuItemId ?? "")?.options,
            addOns,
          );
      if (notChosen.length > 0) {
        toast.error(
          `${itemName}. ${t("menu.chooseRequired", { options: notChosen.join(", ") })}`,
        );
        return false;
      }

      // G-13: cap line quantity. Bundles use a lower soft max so phone taps
      // cannot accidentally order a table-full of Date Night (#80).
      const isBundleLine =
        metadata?.itemType === "bundle" || metadata?.bundleId != null;
      const qtyCap = isBundleLine
        ? GUEST_BUNDLE_QUANTITY_SOFT_MAX
        : GUEST_ORDER_QUANTITY_CAP;
      if (quantity > qtyCap) {
        toast.error(
          isBundleLine
            ? t("menu.bundles.softMax", { max: qtyCap })
            : t("menu.orderErrorQuantityExceeded", { max: qtyCap }),
        );
        return false;
      }

      let applied = true;
      setCart((prevCart) => {
        const resolvedItemType =
          metadata?.itemType || (metadata?.bundleId ? "bundle" : "menu_item");

        // Build a typed CartItem based on the resolved item type
        const buildCartItem = (): CartItem => {
          const base = { name: itemName, price, quantity, specialRequests };
          if (resolvedItemType === "bundle" && metadata?.bundleId != null) {
            return {
              ...base,
              itemType: "bundle",
              bundleId: metadata.bundleId,
              menuItemId: metadata?.menuItemId,
              sourceOfferId: metadata?.sourceOfferId,
              choices: metadata?.choices,
            };
          }
          if (
            resolvedItemType === "bundle_item" &&
            metadata?.parentBundleId != null
          ) {
            return {
              ...base,
              itemType: "bundle_item",
              menuItemId:
                metadata?.menuItemId ??
                menuItemLookup.byName.get(itemName.toLowerCase())?.id ??
                itemName,
              parentBundleId: metadata.parentBundleId,
            };
          }
          if (
            resolvedItemType === "discount" &&
            metadata?.sourceOfferId != null
          ) {
            return {
              ...base,
              itemType: "discount",
              sourceOfferId: metadata.sourceOfferId,
            };
          }
          // Default: menu_item
          return {
            ...base,
            itemType: "menu_item",
            menuItemId:
              metadata?.menuItemId ??
              menuItemLookup.byName.get(itemName.toLowerCase())?.id ??
              itemName,
            addOns,
          };
        };

        // Create a unique identifier that includes add-ons
        const addOnsString = addOns
          ? addOns
              .map((addon) => addon.name)
              .sort()
              .join(",")
          : "";

        const isSameItem = (item: CartItem) => {
          if (item.name !== itemName) return false;
          if (item.price !== price) return false;
          if (item.itemType !== resolvedItemType) return false;
          if (item.specialRequests !== specialRequests) return false;
          const itemMenuItemId =
            "menuItemId" in item ? item.menuItemId : undefined;
          const resolvedMenuItemId =
            metadata?.menuItemId ??
            menuItemLookup.byName.get(itemName.toLowerCase())?.id;
          if (itemMenuItemId !== resolvedMenuItemId) return false;
          if (resolvedItemType === "bundle") {
            const b = item as CartItem & { itemType: "bundle" };
            if (b.bundleId !== metadata?.bundleId) return false;
            if (b.sourceOfferId !== metadata?.sourceOfferId) return false;
            if (
              bundleChoicesKey(b.choices) !==
              bundleChoicesKey(metadata?.choices)
            ) {
              return false;
            }
          }
          if (resolvedItemType === "bundle_item") {
            const bi = item as CartItem & { itemType: "bundle_item" };
            if (bi.parentBundleId !== metadata?.parentBundleId) return false;
          }
          const itemAddOns =
            "addOns" in item ? (item as CartMenuItem).addOns : undefined;
          const itemAddOnsString = itemAddOns
            ? itemAddOns
                .map((addon) => addon.name)
                .sort()
                .join(",")
            : "";
          return itemAddOnsString === addOnsString;
        };

        const existingItem = prevCart.find(isSameItem);

        if (existingItem) {
          const nextQty = existingItem.quantity + quantity;
          if (nextQty > qtyCap) {
            applied = false;
            toast.error(
              isBundleLine
                ? t("menu.bundles.softMax", { max: qtyCap })
                : t("menu.orderErrorQuantityExceeded", { max: qtyCap }),
            );
            return prevCart;
          }
          return prevCart.map((item) =>
            isSameItem(item) ? { ...item, quantity: nextQty } : item,
          );
        } else {
          return [...prevCart, buildCartItem()];
        }
      });
      return applied;
    },
    [
      isOrderingEnabled,
      itemOrderability,
      menuItemLookup,
      showOrderingDisabledToast,
      t,
    ],
  );

  // A dish asked for in the chat or on another page. One with required options
  // opens instead, because nobody else can choose for the guest.
  const [dishToOpen, setDishToOpen] = useState<DishToOpen | null>(null);
  const closeDishToOpen = useCallback(() => setDishToOpen(null), []);
  // The same for a bundle with such a dish in it.
  const [bundleToChoose, setBundleToChoose] = useState<{
    name: string;
    price: number;
    quantity: number;
    dishes: BundleDish[];
    add: (choices: BundleChoice[]) => void;
  } | null>(null);
  const closeBundleToChoose = useCallback(() => setBundleToChoose(null), []);
  const bundleDishes = useCallback(
    (bundle: Bundle) =>
      bundleDishesToChoose(parseBundleItems(bundle), (id) =>
        menuItemLookup.byId.get(id),
      ),
    [menuItemLookup, parseBundleItems],
  );
  const addFromElsewhere = useCallback(
    (
      itemName: string,
      price: number,
      quantity: number,
      notes: string | undefined,
      metadata: {
        itemType: "menu_item" | "bundle";
        menuItemId?: string;
        bundleId?: number;
      },
    ): AiWaiterCartActionOutcome => {
      const id =
        metadata.itemType === "menu_item" ? metadata.menuItemId : undefined;
      const item = id
        ? effectiveCategories
            .flatMap((category) => category.items ?? [])
            .find((dish) => dish.id === id)
        : undefined;
      const required = requiredOptionsNotInCart(item?.options, undefined);
      if (
        item &&
        id &&
        required.length > 0 &&
        isOrderingEnabled &&
        menuItemLookup.byId.get(id)?.isAvailable !== false &&
        itemOrderability[id]?.orderable !== false
      ) {
        // The first one asked for stays open.
        setDishToOpen(
          (open) =>
            open ?? {
              item,
              quantity: Math.min(quantity, GUEST_ORDER_QUANTITY_CAP),
              note: notes,
            },
        );
        return {
          needsChoice: `${itemName}. ${t("menu.chooseRequired", { options: required.join(", ") })}`,
        };
      }
      const bundle =
        metadata.itemType === "bundle"
          ? availableBundles.find(({ id: own }) => own === metadata.bundleId)
          : undefined;
      // Like a dish from the chat: one that needs no choice is simply added.
      const dishes = bundle ? bundleDishes(bundle) : [];
      const needsChoice = dishes.some(({ options }) =>
        options.some((option) => option.is_required),
      );
      if (bundle && needsChoice && isOrderingEnabled) {
        const count = Math.min(quantity, GUEST_BUNDLE_QUANTITY_SOFT_MAX);
        setBundleToChoose(
          (open) =>
            open ?? {
              name: itemName,
              price,
              quantity: count,
              dishes,
              add: (choices) => {
                const isAdded = addToCart(
                  itemName,
                  roundDollars(price + bundleExtras(choices)),
                  count,
                  notes,
                  undefined,
                  { ...metadata, choices },
                );
                if (!isAdded) return;
                toast.success(
                  t("menu.bundles.added", { name: itemName, quantity: count }),
                );
              },
            },
        );
        const options = new Set(
          dishes.flatMap((dish) =>
            dish.options
              .filter((option) => option.is_required)
              .map((option) => option.name),
          ),
        );
        return {
          needsChoice: `${itemName}. ${t("menu.chooseRequired", { options: [...options].join(", ") })}`,
        };
      }
      return addToCart(itemName, price, quantity, notes, undefined, metadata)
        ? "applied"
        : "rejected";
    },
    [
      addToCart,
      availableBundles,
      bundleDishes,
      effectiveCategories,
      isOrderingEnabled,
      itemOrderability,
      menuItemLookup,
      t,
    ],
  );

  const applyPendingCartTarget = useCallback(
    (
      target: PendingCartTarget,
      intent: PendingCartIntent,
    ): boolean | "choosing" => {
      const outcome = addFromElsewhere(
        target.itemName,
        target.price,
        intent.quantity,
        intent.notes,
        target.itemType === "bundle"
          ? { itemType: "bundle", bundleId: target.bundleId }
          : { itemType: "menu_item", menuItemId: target.menuItemId },
      );
      return typeof outcome === "object" ? "choosing" : outcome === "applied";
    },
    [addFromElsewhere],
  );

  const undoPendingCartTarget = useCallback(
    (target: PendingCartTarget, intent: PendingCartIntent) => {
      setCart((current) => undoPendingCartDelta(current, target, intent));
    },
    [],
  );

  const showPendingCartApplied = useCallback(
    (
      target: PendingCartTarget,
      intent: PendingCartIntent,
      undo: () => void,
    ) => {
      toast(
        (tToast) => (
          <PendingCartAppliedNotice
            message={t("aiWaiter.addedToast", {
              qty: intent.quantity,
              name: target.itemName,
            })}
            undoLabel={t("bill.undoRedemption")}
            onUndo={() => {
              undo();
              toast.dismiss(tToast.id);
            }}
          />
        ),
        { duration: 5000 },
      );
    },
    [t],
  );

  const showPendingCartRejected = useCallback(
    (
      reason:
        | "storage"
        | "scope"
        | "expired"
        | "unavailable"
        | "quantity"
        | "mutation",
    ) => {
      if (reason === "quantity") {
        toast.error(
          t("menu.orderErrorQuantityExceeded", {
            max: GUEST_ORDER_QUANTITY_CAP,
          }),
        );
        return;
      }
      toast.error(
        reason === "unavailable" || reason === "expired"
          ? t("errors.menuUnavailableDescription")
          : t("aiWaiter.errConnect"),
      );
    },
    [t],
  );

  const addBundleToCart = useCallback(
    (bundle: Bundle) => {
      if (!bundle.id) return;
      // Debounce rapid taps so fat-finger "Add Bundle" cannot jump to 4× (#80).
      if (bundleAddLockRef.current) return;
      bundleAddLockRef.current = true;
      window.setTimeout(() => {
        bundleAddLockRef.current = false;
      }, 600);

      const blockedChild = parseBundleItems(bundle).find(
        (ref) => itemOrderability[ref.menu_item_id]?.orderable === false,
      );
      if (blockedChild) {
        // #822: closed hours / ordering-off are venue reasons, not an 86.
        const blockedState = itemOrderability[blockedChild.menu_item_id]?.state;
        toast.error(
          blockedState === "business_closed"
            ? t("menu.businessClosed")
            : blockedState === "ordering_disabled"
              ? t("menu.orderingDisabled")
              : t("menu.orderErrorItemUnavailable", {
                  name: blockedChild.name || bundle.name,
                }),
        );
        return;
      }

      const existingQty = cart.reduce((sum, item) => {
        if (item.itemType !== "bundle") return sum;
        const b = item as CartItem & { itemType: "bundle" };
        return b.bundleId === bundle.id ? sum + (item.quantity || 0) : sum;
      }, 0);
      if (existingQty >= GUEST_BUNDLE_QUANTITY_SOFT_MAX) {
        toast.error(
          t("menu.bundles.softMax", { max: GUEST_BUNDLE_QUANTITY_SOFT_MAX }),
        );
        return;
      }

      const add = (choices?: BundleChoice[]) => {
        const applied = addToCart(
          bundle.name,
          roundDollars(bundle.price + bundleExtras(choices ?? [])),
          1,
          "",
          [],
          {
            itemType: "bundle",
            bundleId: bundle.id,
            menuItemId: `bundle:${bundle.id}`,
            choices,
          },
        );
        if (!applied) return;
        const confirmation = t("menu.bundles.added", {
          name: bundle.name,
          quantity: 1,
        });
        setAddedBundleId(bundle.id ?? null);
        setMenuActionStatus(confirmation);
        toast.success(confirmation);
        window.setTimeout(() => {
          setAddedBundleId((current) =>
            current === bundle.id ? null : current,
          );
        }, 2000);
      };
      const dishes = bundleDishes(bundle);
      if (dishes.length === 0 || !isOrderingEnabled) {
        add();
        return;
      }
      const { name, price } = bundle;
      setBundleToChoose({ name, price, quantity: 1, dishes, add });
    },
    [
      addToCart,
      bundleDishes,
      cart,
      isOrderingEnabled,
      itemOrderability,
      parseBundleItems,
      t,
    ],
  );

  const updateCartItemQuantity = useCallback(
    (index: number, newQuantity: number) => {
      // G-13: enforce the per-item cap in the +/- stepper too (addToCart
      // stops the initial add, this stops the UI from incrementing past it).
      setCart((prevCart) => {
        const target = prevCart[index];
        if (!target) return prevCart;
        const cap =
          target.itemType === "bundle"
            ? GUEST_BUNDLE_QUANTITY_SOFT_MAX
            : GUEST_ORDER_QUANTITY_CAP;
        if (newQuantity > cap) {
          toast.error(
            target.itemType === "bundle"
              ? t("menu.bundles.softMax", { max: cap })
              : t("menu.orderErrorQuantityExceeded", { max: cap }),
          );
          return prevCart;
        }
        if (newQuantity <= 0) {
          return prevCart.filter((_, i) => i !== index);
        }
        return prevCart.map((item, i) =>
          i === index ? { ...item, quantity: newQuantity } : item,
        );
      });
      // Cart will be automatically saved by useEffect
    },
    [t],
  );

  const clearCart = useCallback(() => {
    cartEpochRef.current += 1;
    setCart([]);
    setPriceChanges({});
    // The attempt belongs to this cart: the same dishes ordered again later are
    // a new order, not a retry.
    orderSubmissionRef.current = abandonOrderSubmission(
      tableCode,
      orderSubmissionRef.current,
      CART_EXPIRY_MS,
    );
    safeLocalStorage.removeItem(CART_STORAGE_KEY);
  }, [CART_STORAGE_KEY, tableCode]);

  // The browser may show the undiscounted cart subtotal while the quote is in
  // flight, but only the server is allowed to calculate promotions.
  const neutralCartSubtotal = useMemo(() => {
    return cart.reduce((sum, item) => {
      const addOnsTotal =
        item.itemType === "menu_item" && item.addOns
          ? item.addOns.reduce((sum, addon) => sum + addon.price, 0)
          : 0;
      return sum + (item.price + addOnsTotal) * item.quantity;
    }, 0);
  }, [cart]);

  const quoteDraft = useMemo<OrderDraft>(
    () => ({
      bill_id: currentBill?.bill.id,
      items: buildGuestOrderItems(
        cart,
        (lowerName) => menuItemLookup.byName.get(lowerName)?.id,
      ),
      promo_code: appliedPromo?.code || undefined,
    }),
    [appliedPromo, cart, currentBill?.bill.id, menuItemLookup],
  );
  const {
    quote: serverQuote,
    isPending: quotePending,
    error: quoteError,
    isValid: quoteValid,
    blockedLines: quoteBlockedLines,
    refresh: refreshQuote,
  } = useOrderQuote({
    tableCode,
    draft: quoteDraft,
    enabled: isOrderingEnabled && cart.length > 0,
    immediate: showCart,
  });
  // A cart line keeps the price of the moment the dish was added. When the
  // restaurant changed it, show the new one and say so.
  useEffect(() => {
    if (!serverQuote) return;
    const { cart: pricedCart, changed } = applyQuotedPrices(
      cart,
      serverQuote.lines,
    );
    if (changed.length === 0) return;
    setCart(pricedCart);
    setPriceChanges((previous) => ({
      ...previous,
      ...Object.fromEntries(changed.map(({ name, price }) => [name, price])),
    }));
    // The menu behind the cart still shows the old price.
    void loadTranslatedMenu(selectedLanguage || currentLanguage);
  }, [
    cart,
    currentLanguage,
    loadTranslatedMenu,
    selectedLanguage,
    serverQuote,
  ]);
  const isBlockedCartItem = useCallback(
    (item: CartItem, blockedItemIds: ReadonlySet<string>): boolean =>
      cartItemContainsBlockedMenuItem(
        item,
        blockedItemIds,
        (bundleId) => {
          const bundle = availableBundles.find(
            (candidate) => candidate.id === bundleId,
          );
          return bundle
            ? parseBundleItems(bundle).map((ref) => ref.menu_item_id)
            : [];
        },
        (lowerName) => menuItemLookup.byName.get(lowerName)?.id,
      ),
    [availableBundles, menuItemLookup, parseBundleItems],
  );
  // Cart lines to remove before ordering. Closed hours and ordering-off block
  // every line, so they mark none.
  const unavailableCartLines = useMemo(() => {
    const blockedItemIds = new Set(
      quoteBlockedLines
        .filter((line) => {
          // Fewer of this dish can still be ordered.
          if (line.orderability?.state === "insufficient_stock") return false;
          const kind = blockedReasonKind([
            {
              orderabilityState: line.orderability?.state,
              inventoryStatus: menuItemLookup.byId.get(line.key)
                ?.inventoryStatus,
            },
          ]);
          return kind === "out_of_stock" || kind === "unavailable";
        })
        .map((line) => line.key),
    );
    return cart.flatMap((item, index) =>
      isBlockedCartItem(item, blockedItemIds) ? [index] : [],
    );
  }, [cart, isBlockedCartItem, menuItemLookup, quoteBlockedLines]);
  // A line keeps the name of the moment the dish was added. Show the one of the
  // menu behind it, in the language the guest reads now.
  const cartLineName = useCallback(
    (item: CartItem): string => {
      if (item.itemType === "bundle") {
        return (
          availableBundles.find(({ id }) => id === item.bundleId)?.name ||
          item.name
        );
      }
      if (item.itemType !== "menu_item" || !item.menuItemId) return item.name;
      return menuItemLookup.byId.get(item.menuItemId)?.name || item.name;
    },
    [availableBundles, menuItemLookup],
  );
  /** Names the cart lines of which there is not enough left. */
  const insufficientStockMessage = useCallback(
    (menuItemIds: ReadonlySet<string>): string => {
      const names = new Set(
        cart
          .filter((item) => isBlockedCartItem(item, menuItemIds))
          .map(cartLineName),
      );
      return names.size > 0
        ? t("menu.orderErrorInsufficientStockNamed", {
            name: Array.from(names).join(", "),
          })
        : t("menu.orderErrorInsufficientStock");
    },
    [cart, cartLineName, isBlockedCartItem, t],
  );
  // #822: blocked-quote copy names the real reason. Closed hours say closed,
  // ordering-off says ordering off; only item-level blocks say unavailable.
  const quoteBlockedMessage = useMemo(() => {
    const names = new Set(
      unavailableCartLines.map((i) => cartLineName(cart[i])),
    );
    if (names.size > 0) {
      return t("menu.orderErrorItemUnavailable", {
        name: Array.from(names).join(", "),
      });
    }
    const shortItemIds = new Set(
      quoteBlockedLines
        .filter((line) => line.orderability?.state === "insufficient_stock")
        .map((line) => line.key),
    );
    if (shortItemIds.size > 0) return insufficientStockMessage(shortItemIds);
    const kind: BlockedReasonKind | null = blockedReasonKind(
      quoteBlockedLines.map((line) => ({
        orderabilityState: line.orderability?.state,
        // line.key is the menu_item_id (backend quote lines key by it); the
        // catalog's sticky inventoryStatus lets an 86'd item outrank the
        // after-hours business_closed remap so cart copy matches the tile.
        inventoryStatus: menuItemLookup.byId.get(line.key)?.inventoryStatus,
      })),
    );
    if (kind === "out_of_stock") return t("menu.outOfStock");
    if (kind === "business_closed") return t("menu.businessClosed");
    if (kind === "ordering_disabled") return t("menu.orderingDisabled");
    return t("menu.orderErrorItemUnavailableGeneric");
  }, [
    cart,
    cartLineName,
    insufficientStockMessage,
    menuItemLookup,
    quoteBlockedLines,
    t,
    unavailableCartLines,
  ]);
  /** Cart dishes without an option the restaurant requires. */
  const orderErrorOptionRequiredMessage = useCallback(() => {
    const names = cart
      .filter((item) => {
        if (item.itemType === "bundle") {
          const bundle = availableBundles.find(({ id }) => id === item.bundleId);
          return (
            bundle !== undefined &&
            bundleNeedsChoice(
              parseBundleItems(bundle),
              (id) => menuItemLookup.byId.get(id),
              item.choices,
            )
          );
        }
        return (
          item.itemType === "menu_item" &&
          requiredOptionsNotInCart(
            menuItemLookup.byId.get(item.menuItemId)?.options,
            item.addOns,
          ).length > 0
        );
      })
      .map(cartLineName);
    return names.length > 0
      ? t("menu.orderErrorOptionRequired", { name: names.join(", ") })
      : t("menu.orderErrorGeneric");
  }, [
    availableBundles,
    cart,
    cartLineName,
    menuItemLookup,
    parseBundleItems,
    t,
  ]);
  const quoteErrorMessage = useMemo(() => {
    if (!quoteError) return "";
    const info = guestOrderErrorInfo(quoteError);
    if (info.isNetwork) return t("errors.networkErrorDescription");
    if (info.status === 429) return t("errors.billBusyTitle");
    if (info.code === "option_required") {
      return orderErrorOptionRequiredMessage();
    }
    return t("errors.menuUnavailableDescription");
  }, [orderErrorOptionRequiredMessage, quoteError, t]);
  const promotionPreview = useMemo(() => {
    if (!serverQuote)
      return {
        baseSubtotal: neutralCartSubtotal,
        discountTotal: 0,
        autoDiscountTotal: 0,
        promoDiscount: 0,
        discountedSubtotal: neutralCartSubtotal,
        netSubtotal: neutralCartSubtotal,
        tax: 0,
        serviceFee: 0,
        tip: 0,
        finalTotal: neutralCartSubtotal,
        applied: [],
      };
    const discount = Number(serverQuote.discount);
    return {
      baseSubtotal: Number(serverQuote.subtotal),
      discountTotal: discount,
      autoDiscountTotal: appliedPromo ? 0 : discount,
      promoDiscount: appliedPromo ? discount : 0,
      discountedSubtotal: Number(serverQuote.net_subtotal),
      netSubtotal: Number(serverQuote.net_subtotal),
      tax: Number(serverQuote.tax),
      serviceFee: Number(serverQuote.service_fee),
      tip: Number(serverQuote.tip),
      finalTotal: Number(serverQuote.total),
      applied: [],
    };
  }, [appliedPromo, neutralCartSubtotal, serverQuote]);

  const shownCart = useMemo(
    () =>
      cart.map((item): CartItem => {
        const name = cartLineName(item);
        if (item.itemType !== "bundle") return { ...item, name };
        return {
          ...item,
          name,
          choices: item.choices?.map((choice) => ({
            ...choice,
            name: menuItemLookup.byId.get(choice.menuItemId)?.name ?? choice.name,
          })),
        };
      }),
    [cart, cartLineName, menuItemLookup],
  );

  const cartItemCount = useMemo(() => {
    return cart.reduce((total, item) => total + item.quantity, 0);
  }, [cart]);

  /** The server knows an earlier order of this phone. Nothing new was placed. */
  const showEarlierOrder = useCallback(
    (error: unknown, code: string | undefined) => {
      const placed = (getApiErrorData(error) ?? {}) as Partial<
        GuestCheckoutResult & { request_id: string }
      >;
      const submission = orderSubmissionRef.current;
      orderSubmissionRef.current = forgetOrderKeys(
        tableCode,
        submission,
        code === "previous_order_placed"
          ? placed.request_id
            ? [placed.request_id]
            : (submission?.earlier ?? [])
          : // This key itself was answered.
            [submission?.key ?? ""],
      );
      // The guest looks at the order that arrived before anything else is sent.
      setShowCart(false);
      if (placed.bill && placed.order) {
        setCurrentBill({ bill: placed.bill, items: [] });
        showSentOrder(placed.bill.public_token ?? "", placed.order);
      }
      toast(t("menu.orderEarlierPlaced"), { duration: 12000 });
    },
    [showSentOrder, t, tableCode],
  );

  // G-1/G-9: map backend error codes to truthful, translated messages.
  // item_unavailable additionally cross-checks the cart against the menu
  // lookup and offers a tap-to-remove affordance for the offending line(s).
  const handleGuestOrderError = useCallback(
    (
      error: unknown,
      context: {
        path: "create-bill" | "add-items";
        orderRequestSent: boolean;
      },
    ) => {
      const errorInfo = guestOrderErrorInfo(error);
      if (
        errorInfo.code === "previous_order_placed" ||
        // A later order, sent from another tab, took the place of this one.
        errorInfo.code === "order_replaced" ||
        // This order was placed, and staff moved its bill to another table.
        errorInfo.code === "idempotency_conflict"
      ) {
        showEarlierOrder(error, errorInfo.code);
        return;
      }
      const presentation = presentGuestOrderError(errorInfo, context);
      if (errorInfo.code === "price_changed") {
        // Nothing was ordered. The new quote puts the new prices and a notice in
        // the open cart, and the guest decides again.
        refreshQuote();
        toast(t(presentation.messageKey), { duration: 8000 });
        return;
      }

      if (presentation.offerRemoveItem) {
        const blockedItemIds = new Set(
          errorInfo.blockedItems?.map((item) => item.menuItemId) || [],
        );
        if (errorInfo.blockedItems) {
          setItemOrderability((previous) => {
            const next = { ...previous };
            for (const blocked of errorInfo.blockedItems || []) {
              next[blocked.menuItemId] = {
                state: blocked.reason,
                orderable: false,
              };
            }
            return next;
          });
        }
        const isUnavailableCartItem = (item: CartItem): boolean => {
          if (blockedItemIds.size > 0) {
            return isBlockedCartItem(item, blockedItemIds);
          }
          if (item.itemType !== "menu_item") return false;
          const entry =
            (item.menuItemId
              ? menuItemLookup.byId.get(item.menuItemId)
              : undefined) ||
            menuItemLookup.byName.get(item.name.toLowerCase());
          return entry?.isAvailable === false;
        };
        const unavailableItems = cart.filter(isUnavailableCartItem);
        const names = unavailableItems.map(cartLineName);
        const message =
          names.length > 0
            ? t("menu.orderErrorItemUnavailable", { name: names.join(", ") })
            : t("menu.orderErrorItemUnavailableGeneric");
        toast.error(
          (tToast) => (
            <span className="flex items-center gap-3">
              <span>{message}</span>
              {unavailableItems.length > 0 && (
                <button
                  type="button"
                  onClick={() => {
                    // Re-evaluate the live cart by identity. Capturing the
                    // indexes from toast-open time could delete a different
                    // line after the guest edited the cart.
                    setCart((prev) =>
                      prev.filter((item) => !isUnavailableCartItem(item)),
                    );
                    toast.dismiss(tToast.id);
                  }}
                  className="font-semibold underline"
                >
                  {t("menu.remove")}
                </button>
              )}
            </span>
          ),
          { duration: 8000 },
        );
        return;
      }

      if (presentation.messageKey === "menu.orderErrorInsufficientStock") {
        const short = errorInfo.blockedItems?.filter(
          (item) => item.reason === "insufficient_stock",
        );
        toast.error(
          insufficientStockMessage(
            new Set(short?.map((item) => item.menuItemId)),
          ),
        );
        return;
      }

      if (presentation.messageKey === "menu.orderErrorOptionRequired") {
        toast.error(orderErrorOptionRequiredMessage());
        return;
      }

      toast.error(t(presentation.messageKey, presentation.params));
    },
    [
      cart,
      cartLineName,
      insufficientStockMessage,
      isBlockedCartItem,
      menuItemLookup,
      orderErrorOptionRequiredMessage,
      refreshQuote,
      showEarlierOrder,
      t,
    ],
  );

  // Shared submit core for both paths. Clears the idempotency key and the
  // cart ONLY here, after createGuestOrder resolved (confirmed success).
  const submitCartAsOrder = useCallback(
    async (bill: BillWithItemsResponse | null) => {
      const items = buildGuestOrderItems(
        cart,
        (lowerName) => menuItemLookup.byName.get(lowerName)?.id,
      );
      const signature = buildCartSignature(tableCode, items);
      const submission = nextOrderSubmission(
        tableCode,
        signature,
        orderSubmissionRef.current,
        CART_EXPIRY_MS,
        randomUUID,
      );
      orderSubmissionRef.current = submission;

      const checkout = await createGuestOrder(
        tableCode,
        {
          bill_id: bill?.bill.id,
          items,
          promo_code: appliedPromo?.code || undefined,
          // The total on the button: a dearer order is refused, not billed unseen.
          expected_total: serverQuote?.total,
          // Earlier orders of this phone without an answer. When one of them
          // did arrive, the server says so and places nothing.
          ...(submission.earlier.length > 0
            ? { replaces_request_ids: submission.earlier }
            : {}),
        },
        { idempotencyKey: submission.key },
      );

      // Confirmed success — clear cart BEFORE updating bill chrome so diners
      // never see dual totals (floating cart + BILL badge) (#76).
      orderSubmissionRef.current = null;
      clearOrderSubmission(tableCode);
      clearCart();
      setAppliedPromo(null);
      setShowCart(false);
      setCurrentBill({ bill: checkout.bill, items: [] });
      // The strip above the navigation answers "did it arrive?" from here on.
      showSentOrder(checkout.bill.public_token ?? "", checkout.order);
      focusAfterDialog(() =>
        document.querySelector<HTMLElement>(
          '[data-testid="guest-order-strip"]',
        ),
      );
      return checkout;
    },
    [
      cart,
      menuItemLookup,
      tableCode,
      appliedPromo,
      serverQuote,
      clearCart,
      showSentOrder,
    ],
  );

  // Persist the guest-entered fiscal identity (e.g. AFIP CUIT) to a bill,
  // best-effort. Shared by BOTH order paths: the create-bill path knows the bill
  // number only after creation, and the add-items path must apply it too — a
  // guest who enters their CUIT when a bill already exists (another phone opened
  // it, or they add a later round) would otherwise have it silently dropped and
  // get no/incorrect fiscal invoice. A failure here must never block the order.
  const persistFiscalIdentityToBill = useCallback(
    async (billToken?: string) => {
      if (
        !shouldShowFiscalIdentityFields({
          country: tableData?.business?.address?.country,
        })
      ) {
        return;
      }
      const fiscal = fiscalIdentityRef.current;
      const fiscalPayload = fiscalIdentityToPayload(fiscal.value);
      if (fiscal.valid && Object.keys(fiscalPayload).length > 0 && billToken) {
        try {
          await setBillFiscalCustomerByNumber(billToken, fiscalPayload);
        } catch {
          // Non-fatal: the operator can still set fiscal identity later.
        }
      }
    },
    [tableData?.business?.address?.country],
  );

  const handleCreateBill = useCallback(async () => {
    if (!isOrderingEnabled) {
      showOrderingDisabledToast();
      return;
    }

    if (!tableData) return;

    setOrderLoading(true);
    let orderRequestSent = false;
    try {
      orderRequestSent = true;
      const checkout = await submitCartAsOrder(null);

      // Atomic checkout returns the newly-created bill capability, so fiscal
      // identity can be persisted without a separate empty-bill mutation.
      await persistFiscalIdentityToBill(guestBillRef(checkout.bill));

    } catch (error) {
      handleGuestOrderError(error, {
        path: "create-bill",
        orderRequestSent,
      });
    } finally {
      setOrderLoading(false);
    }
    // Always re-sync table/bill state — including after a conflict or a
    // failed submit — so the next attempt routes through the right path.
    await loadTableData({ silent: true });
  }, [
    isOrderingEnabled,
    showOrderingDisabledToast,
    tableData,
    submitCartAsOrder,
    persistFiscalIdentityToBill,
    handleGuestOrderError,
    loadTableData,
  ]);

  const handleAddItemsToBill = useCallback(async () => {
    if (!isOrderingEnabled) {
      showOrderingDisabledToast();
      return;
    }

    if (!currentBill || cart.length === 0 || !tableData) return;

    setOrderLoading(true);
    try {
      // Apply any guest-entered fiscal identity to the existing bill too, so a
      // CUIT entered on this add-items round isn't dropped (the create-bill path
      // already does this; this is the parity fix).
      await persistFiscalIdentityToBill(guestBillRef(currentBill.bill));
      await submitCartAsOrder(currentBill);
    } catch (error) {
      handleGuestOrderError(error, {
        path: "add-items",
        orderRequestSent: true,
      });
    } finally {
      setOrderLoading(false);
    }
    await loadTableData({ silent: true });
  }, [
    isOrderingEnabled,
    showOrderingDisabledToast,
    currentBill,
    cart.length,
    tableData,
    submitCartAsOrder,
    persistFiscalIdentityToBill,
    handleGuestOrderError,
    loadTableData,
  ]);

  // Only the bill is read again after an event, not the menu: every phone at
  // the table does this, on one shared request budget. An event that opens the
  // bill calls both handlers below.
  const billReadQueuedRef = useRef(false);
  const queueBillRead = useCallback(() => {
    if (billReadQueuedRef.current) return;
    billReadQueuedRef.current = true;
    queueMicrotask(() => {
      billReadQueuedRef.current = false;
      const generation = loadGenerationRef.current;
      const isLatestBill = askForBill();
      void getOpenBillByTableCode(tableCode, { disableCache: true })
        .then((latest) => {
          if (loadGenerationRef.current !== generation || !isLatestBill()) {
            return;
          }
          if (latest?.bill) {
            setCurrentBill(latest);
          }
        })
        .catch(() => undefined);
    });
  }, [askForBill, tableCode]);

  // Read when the bill's end is known, which takes a request.
  const cartRef = useRef(cart);
  cartRef.current = cart;
  const handleActiveBillChange = useCallback(
    (hasActiveBill: boolean) => {
      if (hasActiveBill) {
        queueBillRead();
        return;
      }
      if (!currentBill) return;
      setCurrentBill(null);
      // The cart goes with the bill. Someone at the table may have dishes in it
      // that were never sent, and would wait for them.
      const emptyCart = () => {
        const names = new Set(cartRef.current.map(cartLineName));
        clearCart();
        if (names.size === 0) return;
        toast(
          t("menu.cartNotOrdered", {
            names: Array.from(names, isolateBidi).join(", "),
          }),
          { duration: 10000 },
        );
      };
      const billEnded = () => {
        emptyCart();
        toast(t("bill.billClosedMessage"));
      };
      const billPaid = () => {
        emptyCart();
        toast((shown) => (
          <span className="flex flex-wrap items-center gap-x-3">
            <span>{t("bill.billPaid")}</span>
            <Link
              href={`/t/${tableCode}/bill`}
              prefetch={false}
              onClick={() => toast.dismiss(shown.id)}
              className="inline-flex min-h-11 items-center font-semibold text-brand-dark hover:underline"
            >
              {t("menu.viewBill")}
            </Link>
          </span>
        ));
      };
      const token = tryGuestBillRef(currentBill.bill);
      if (!token) {
        billEnded();
        return;
      }
      // A bill that emptied because its order was cancelled is voided. The
      // visit goes on, so what the guest is choosing now stays in the cart.
      void getBillByNumber(token)
        .then(async (latest) => {
          if (latest?.bill?.status === "paid") {
            billPaid();
            return;
          }
          const reason =
            latest?.bill?.status === "voided"
              ? await voidedBillReason(token)
              : "closed";
          if (reason === "closed") {
            billEnded();
          } else if (reason === "cancelled_by_guest") {
            toast(t("orders.cancelled"), { id: ORDER_CANCELLED_TOAST_ID });
          }
          // A refusal by the restaurant stays in the order strip.
        })
        .catch(billEnded);
    },
    [cartLineName, clearCart, currentBill, queueBillRead, t, tableCode],
  );

  // Something changed on the bill: its total for the navigation, and its orders.
  const handleBillEvent = useCallback(() => {
    setOrderRevision((revision) => revision + 1);
    queueBillRead();
  }, [queueBillRead]);

  const { connected: billStreamConnected } = useGuestBillSync({
    tableCode,
    hasActiveBill: Boolean(currentBill?.bill),
    billToken: currentBill?.bill?.public_token,
    ready: billLookedFor,
    onActiveBillChange: handleActiveBillChange,
    onBillEvent: handleBillEvent,
  });
  useEffect(() => {
    setStreamConnected(billStreamConnected);
  }, [billStreamConnected]);

  useEffect(() => {
    loadTableData();
    return () => {
      // Bump generation so in-flight loads can't update state after unmount.
      loadGenerationRef.current += 1;
    };
  }, [tableCode, loadTableData]);

  if (shouldShowMenuLoadingGate(loading, tableData, tableCode)) {
    return (
      <div className="min-h-[100dvh] bg-warm-50">
        {/* Skeleton mirroring the real menu shell so the screen looks like
            the page-in-progress rather than a generic spinner. The few
            extra DOM nodes here matter because the bare spinner read as a
            blank screen for ~4s on slower connections. */}
        <div className="sticky top-0 z-10 border-b border-warm-200 bg-warm-50/95 backdrop-blur">
          <div className="mx-auto flex max-w-3xl items-center justify-between gap-3 px-4 py-3">
            <div className="h-10 w-10 animate-pulse rounded-full bg-warm-200/80" />
            <div className="h-8 flex-1 max-w-xs animate-pulse rounded-full bg-warm-200/80" />
            <div className="h-10 w-10 animate-pulse rounded-full bg-warm-200/80" />
          </div>
          <div className="mx-auto flex max-w-3xl gap-2 overflow-hidden px-4 pb-3">
            {Array.from({ length: 4 }).map((_, i) => (
              <div
                key={i}
                className="h-8 w-20 animate-pulse rounded-full bg-warm-200/80"
              />
            ))}
          </div>
        </div>
        <div className="mx-auto max-w-3xl space-y-3 px-4 pt-5">
          {Array.from({ length: 5 }).map((_, i) => (
            <div
              key={i}
              className="flex gap-3 rounded-2xl border border-warm-200 bg-white p-3"
            >
              <div className="h-20 w-20 shrink-0 animate-pulse rounded-xl bg-warm-100" />
              <div className="flex-1 space-y-2 pt-1">
                <div className="h-4 w-3/4 animate-pulse rounded bg-warm-100" />
                <div className="h-3 w-full animate-pulse rounded bg-warm-100" />
                <div className="h-3 w-1/2 animate-pulse rounded bg-warm-100" />
              </div>
            </div>
          ))}
        </div>
        <span className="sr-only" role="status" aria-live="polite">
          {t("menu.loadingMenu")}
        </span>
      </div>
    );
  }

  if (!tableData) {
    const isNetwork = tableLoadError === "network";
    if (busySecondsLeft !== null) {
      return (
        <GuestBusyScreen
          secondsLeft={busySecondsLeft}
          onRetry={() => void loadTableData()}
        />
      );
    }
    return (
      <div className="flex min-h-[100dvh] items-center justify-center bg-warm-50 px-6">
        <div className="max-w-md w-full text-center">
          <p className="text-label uppercase text-ink-500 mb-3">
            {isNetwork ? "…" : "404"}
          </p>
          <h1 className="font-title text-heading-lg text-ink-950 mb-4">
            {isNetwork ? t("errors.networkError") : t("errors.tableNotFound")}
          </h1>
          <p className="text-body text-ink-600 mb-8">
            {isNetwork
              ? t("errors.networkErrorDescription")
              : t("errors.tableNotFoundDescription", { tableCode })}
          </p>
          <div className="flex flex-col gap-3">
            <button
              onClick={() => window.location.reload()}
              className="inline-flex items-center justify-center rounded-full bg-brand px-6 py-3 text-sm font-semibold text-white transition-colors hover:bg-brand-dark focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand-dark focus-visible:ring-offset-2 focus-visible:ring-offset-warm-50"
            >
              {t("errors.tableNotFoundRetry")}
            </button>
            <Link
              href="/"
              className="inline-flex items-center justify-center rounded-full border border-ink-200 bg-white px-6 py-3 text-sm font-semibold text-ink-700 transition-colors hover:bg-ink-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ink-400 focus-visible:ring-offset-2 focus-visible:ring-offset-warm-50"
            >
              {t("errors.tableNotFoundGoHome")}
            </Link>
            {!isNetwork && (
              <p className="text-body-sm text-ink-500 mt-2">
                {t("errors.tableNotFoundHelp")}
              </p>
            )}
          </div>
        </div>
      </div>
    );
  }

  const { business, categories } = tableData;
  const showCartBar = isOrderingEnabled && cartItemCount > 0;

  // Use translated categories if available, otherwise fall back to original
  const displayCategories =
    translatedCategories.length > 0 ? translatedCategories : categories;

  // Safety check for categories data (similar to BillCreator fix)
  const safeCategories = Array.isArray(displayCategories)
    ? displayCategories
    : [];
  const menuHasDishes = safeCategories.some(
    (category) => (category.items?.length ?? 0) > 0,
  );

  return (
    <div className="relative min-h-[100dvh] bg-warm-50">
      <PendingCartRouteConsumer
        tableCode={tableCode}
        ready={
          !loading &&
          canonicalPendingCartTableCode(tableData.table.table_code) ===
            canonicalPendingCartTableCode(tableCode) &&
          cartRestoreReadyTable === tableCode &&
          menuLocaleReadyFor ===
            `${canonicalPendingCartTableCode(tableCode) ?? ""}:${selectedLanguage || currentLanguage || businessDefaultLanguage || "en"}`
        }
        categories={safeCategories}
        bundles={availableBundles}
        orderability={itemOrderability}
        cart={cart}
        addToCart={applyPendingCartTarget}
        undo={undoPendingCartTarget}
        onApplied={showPendingCartApplied}
        onRejected={showPendingCartRejected}
      />
      {/* Combined sticky shell: brand bar + search + category rail.
          One backdrop-blur surface, one shadow, one border. */}
      <div
        ref={chromeRef}
        className={`${chromeTooTall ? "relative" : "sticky top-0"} z-40 border-b border-warm-200 bg-warm-50/85 backdrop-blur-xl`}
        data-testid="guest-menu-chrome"
        data-compact={chromeCompact ? "true" : "false"}
      >
        <div
          className={`mx-auto flex w-full max-w-2xl flex-wrap items-center gap-3 px-4 sm:px-6 transition-[padding] ${guestMenuChromeBarPaddingClass(chromeCompact)}`}
        >
          <Link
            prefetch={false}
            href={`/t/${tableCode}`}
            className="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-xl border border-warm-200 bg-white text-ink-700 transition-colors hover:border-ink-300 hover:text-ink-900"
            aria-label={t("navigation.table")}
          >
            <ArrowLeft className="h-5 w-5 rtl:rotate-180" strokeWidth={1.75} />
          </Link>

          {/* The minimum grows with the text, so large text wraps the buttons
              instead of squeezing the name. */}
          <div className="min-w-[7rem] max-w-full flex-1">
            {/* RV-4: hide table label when compact to reclaim ~20–24px. */}
            {guestMenuChromeShowsTableLabel(chromeCompact) ? (
              <p
                className="truncate text-label uppercase text-ink-500"
                data-testid="guest-menu-table-label"
              >
                {guestTableName(t("menu.tableLabel"), tableData.table.name)}
              </p>
            ) : null}
            {/* The business name is the page-level h1 — guests landing from a
                QR scan deserve a real <h1> for SEO and screen-reader
                orientation. Visual styling preserved. */}
            <h1
              data-testid="guest-menu-business-title"
              dir="auto"
              className={`line-clamp-2 font-title text-ink-950 rtl:[text-align:right] ${guestMenuChromeTitleClass(chromeCompact)}`}
            >
              {business.name}
            </h1>
          </div>

          {business.logo && (
            <FailsafeImage
              src={business.logo}
              alt={business.name}
              wrapperClassName="hidden h-9 w-9 flex-shrink-0 overflow-hidden rounded-lg border border-warm-200 bg-white sm:block"
            />
          )}

          <div ref={setAssistantSlot} className="contents" />

          {isOrderingEnabled && (
            <button
              type="button"
              onClick={() => setShowCart(true)}
              className="relative flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-xl border border-warm-200 bg-white text-ink-700 transition-colors hover:border-ink-300 hover:text-ink-900"
              aria-label={
                cartItemCount > 0
                  ? t("accessibility.cartButton", { count: cartItemCount })
                  : t("menu.viewCart")
              }
            >
              <ShoppingCart className="h-5 w-5" strokeWidth={1.75} />
              {cartItemCount > 0 && (
                <span className="absolute -top-1.5 -end-1.5 inline-flex h-5 min-w-[1.25rem] items-center justify-center rounded-full bg-brand px-1.5 text-[10px] font-semibold tabular-nums text-white shadow-sm">
                  {cartItemCount}
                </span>
              )}
            </button>
          )}
        </div>

        {/* Nothing to search or filter until there is a dish. */}
        {menuHasDishes ? (
          <div className="mx-auto w-full max-w-2xl px-4 pb-3 sm:px-6">
            {/* RV-3: gap-3 (12px) between search and filters — SC 2.5.8 spacing;
                do not bump input height (target is already h-10 / 40px). */}
            <div className="flex flex-wrap items-center gap-3">
              <div className="min-w-[8rem] flex-1">
                <GuestMenuSearchField
                  value={searchQuery}
                  onChange={setSearchQuery}
                  label={
                    t("menu.search.placeholder") || "Search menu items..."
                  }
                />
              </div>

              <MenuViewRadiogroup
                value={viewMode}
                onChange={setViewMode}
                label={t("menu.viewMode.label") || "Menu view"}
                optionLabels={{
                  detailed: t("menu.viewMode.detailed") || "Detailed list",
                  compact: t("menu.viewMode.compact") || "Compact grid",
                  grid: t("menu.viewMode.grid") || "Image grid",
                  "category-tabs":
                    t("menu.viewMode.categoryTabs") || "By category",
                }}
              />

              {hasFilters ? (
                <Button
                  variant={showFilters ? "solid" : "bordered"}
                  size="sm"
                  aria-label={t("menu.filters.title") || "Filters"}
                  aria-expanded={showFilters}
                  aria-controls={GUEST_MENU_FILTERS_PANEL_ID}
                  title={t("menu.filters.title") || "Filters"}
                  onPress={() => setShowFilters(!showFilters)}
                  startContent={
                    <Filter className="h-4 w-4" strokeWidth={1.75} />
                  }
                  className={`h-10 ${
                    showFilters
                      ? "bg-brand text-white border-brand"
                      : "border-warm-200 text-ink-700 hover:border-ink-300 hover:text-ink-900"
                  }`}
                >
                  <span className="hidden sm:inline">
                    {t("menu.filters.title") || "Filters"}
                  </span>
                </Button>
              ) : null}
              {(searchQuery || selectedFilters.size > 0) && (
                <Button
                  variant="light"
                  size="sm"
                  onPress={clearAllFilters}
                  startContent={<X className="h-4 w-4" strokeWidth={1.75} />}
                  className="h-10 text-ink-500 hover:text-ink-900"
                  aria-label={t("menu.filters.clear") || "Clear"}
                >
                  <span className="hidden sm:inline">
                    {t("menu.filters.clear") || "Clear"}
                  </span>
                </Button>
              )}
            </div>

            {showFilters && hasFilters && (
              <div
                id={GUEST_MENU_FILTERS_PANEL_ID}
                className="mt-3 max-h-[45dvh] space-y-3 overflow-y-auto rounded-xl border border-warm-200 bg-white p-3"
              >
                <MenuFilterToggles
                  filters={availableFilters.diets}
                  selected={selectedFilters}
                  getLabel={getFilterLabel}
                  onToggle={toggleFilter}
                  groupLabel={t("menu.filters.diets")}
                />
                <MenuFilterToggles
                  filters={availableFilters.allergens}
                  selected={selectedFilters}
                  getLabel={getFilterLabel}
                  onToggle={toggleFilter}
                  groupLabel={t("menu.filters.hideAllergens")}
                />
                {availableFilters.allergens.length > 0 ? (
                  <p className="text-xs text-ink-600">
                    {t("menu.filters.allergenHint")}
                  </p>
                ) : null}
              </div>
            )}

            {/* Category rail — same sticky shell, no second sticky position.
                Buttons scroll to the matching category section AND sync the
                URL hash so guests can deep-link / share a specific course. */}
            <CategoryTabs
              categories={menuDisplayCategories.map((category, index) => ({
                slug: slugifyCategoryName(category.name, index),
                name: category.name,
              }))}
              activeIndex={activeCategory}
              getAnchorId={(_category, index) => `category-${index}`}
              onSelect={(index) => {
                if (viewMode === "category-tabs") {
                  setActiveCategory(index);
                }
              }}
            />
          </div>
        ) : null}
      </div>

      {/* Menu Content */}
      <div
        role="status"
        aria-live="polite"
        className="sr-only"
        data-testid="guest-menu-action-status"
      >
        {menuActionStatus}
      </div>
      <div className="mx-auto w-full max-w-2xl px-4 py-6 sm:px-6 sm:py-8">
        {/* Banner priority: kitchen off > hours closed. Persistent, non-dismissible. */}
        {!kitchenOrdersOn ? (
          <div
            role="status"
            className="mb-6 flex items-start gap-3 rounded-2xl border border-warm-200 bg-warm-50 px-4 py-3"
          >
            <Info
              className="mt-0.5 h-5 w-5 flex-shrink-0 text-brand"
              strokeWidth={1.75}
            />
            <p className="flex-1 text-sm text-ink-700">
              {t("menu.orderingDisabled")}
            </p>
          </div>
        ) : isBusinessClosed ? (
          <GuestClosedBanner className="mb-6" />
        ) : null}
        {/* Mute offers/bundles order CTAs when closed — hide merchandising strip. */}
        {!isBusinessClosed &&
          (filteredOffers.length > 0 || filteredBundles.length > 0) && (
            <section
              data-testid="menu-offers-bundles"
              className="mb-8 space-y-3"
            >
              {filteredOffers.length > 0 && (
                <div className="overflow-hidden rounded-2xl border border-amber-200 bg-amber-50/60">
                  <header className="flex items-center justify-between gap-3 px-4 pt-4 pb-2">
                    <h3 className="text-label uppercase text-amber-800">
                      {t("menu.offers.title")}
                    </h3>
                    <span className="rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-semibold tabular-nums text-amber-800">
                      {filteredOffers.length}
                    </span>
                  </header>
                  <ul className="divide-y divide-amber-200/70">
                    {filteredOffers.map((offer) => (
                      <li
                        key={offer.id || offer.name}
                        className="flex items-start gap-3 px-4 py-3"
                      >
                        {offer.image && (
                          <FailsafeImage
                            src={offer.image}
                            alt={offer.name}
                            wrapperClassName="h-12 w-12 flex-shrink-0 overflow-hidden rounded-lg border border-amber-200"
                          />
                        )}
                        <div className="min-w-0 flex-1">
                          <p
                            dir="auto"
                            className="truncate text-sm font-semibold text-ink-900"
                          >
                            {offer.name}
                          </p>
                          {offer.description && (
                            <p dir="auto" className="line-clamp-2 text-xs text-ink-600">
                              {offer.description}
                            </p>
                          )}
                        </div>
                        <span className="flex-shrink-0 rounded-full bg-white px-2.5 py-1 text-xs font-semibold tabular-nums text-amber-800 ring-1 ring-amber-200">
                          {/* Fixed-amount offers should show their currency,
                            not a bare number — previously read like
                            "-1.50" which is ambiguous next to "-15%". */}
                          {offer.discount_type === "percentage"
                            ? isolateBidi(`-${offer.discount_value}%`)
                            : isolateBidi(`-${fmtCurrency(offer.discount_value)}`)}
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              {filteredBundles.length > 0 && (
                <div className="overflow-hidden rounded-2xl border border-brand/30 bg-brand/[0.04]">
                  <header className="flex items-center justify-between gap-3 px-4 pt-4 pb-2">
                    <h3 className="text-label uppercase text-brand">
                      {t("menu.bundles.title")}
                    </h3>
                    <span className="rounded-full bg-brand/10 px-2 py-0.5 text-[11px] font-semibold tabular-nums text-brand">
                      {filteredBundles.length}
                    </span>
                  </header>
                  <ul className="divide-y divide-brand/20">
                    {filteredBundles.map((bundle) => {
                      const refs = parseBundleItems(bundle);
                      const bundleBlocked = refs.some(
                        (ref) =>
                          itemOrderability[ref.menu_item_id]?.orderable ===
                          false,
                      );
                      // #822: label the block honestly — closed hours and
                      // ordering-off are venue reasons, only an 86 is stock.
                      const bundleBlockedReason: BlockedReasonKind | null =
                        bundleBlocked
                          ? blockedReasonKind(
                              refs
                                .filter(
                                  (ref) =>
                                    itemOrderability[ref.menu_item_id]
                                      ?.orderable === false,
                                )
                                .map((ref) => ({
                                  orderabilityState:
                                    itemOrderability[ref.menu_item_id]?.state,
                                  inventoryStatus: menuItemLookup.byId.get(
                                    ref.menu_item_id,
                                  )?.inventoryStatus,
                                })),
                            )
                          : null;
                      const bundleWarning = refs.some((ref) => {
                        const state = itemOrderability[ref.menu_item_id]?.state;
                        return state === "inventory_warning";
                      });
                      const regularTotal = getBundleRegularTotal(bundle);
                      const savings = Math.max(regularTotal - bundle.price, 0);
                      return (
                        <li
                          key={bundle.id || bundle.name}
                          className="px-4 py-3"
                        >
                          <div className="flex items-start gap-3">
                            {bundle.image && (
                              <FailsafeImage
                                src={bundle.image}
                                alt={bundle.name}
                                wrapperClassName="h-12 w-12 flex-shrink-0 overflow-hidden rounded-lg border border-brand/20"
                              />
                            )}
                            <div className="min-w-0 flex-1">
                              <p
                                dir="auto"
                                className="truncate text-sm font-semibold text-ink-900"
                              >
                                {bundle.name}
                              </p>
                              {bundle.description ? (
                                <p dir="auto" className="line-clamp-2 text-xs text-ink-600">
                                  {bundle.description}
                                </p>
                              ) : (
                                <p
                                  dir="auto"
                                  className="line-clamp-2 text-xs text-ink-500"
                                >
                                  {refs
                                    .map((ref) => {
                                      const itemName =
                                        ref.name ||
                                        menuItemLookup.byId.get(
                                          ref.menu_item_id,
                                        )?.name ||
                                        ref.menu_item_id;
                                      return isolateBidi(`${ref.quantity}× ${itemName}`);
                                    })
                                    .join(" · ")}
                                </p>
                              )}
                              {bundleBlockedReason &&
                                (bundleBlockedReason === "business_closed" ||
                                bundleBlockedReason === "ordering_disabled" ? (
                                  <p className="mt-1 text-xs font-medium text-ink-600">
                                    {bundleBlockedReason === "business_closed"
                                      ? t("menu.businessClosed")
                                      : t("menu.orderingDisabled")}
                                  </p>
                                ) : (
                                  <p className="mt-1 text-xs font-semibold text-rose-700">
                                    {bundleBlockedReason === "out_of_stock"
                                      ? t("menu.outOfStock")
                                      : t("menu.unavailable")}
                                  </p>
                                ))}
                              {!bundleBlocked && bundleWarning && (
                                <p className="mt-1 text-xs font-semibold text-amber-700">
                                  {t("menu.lowStock")}
                                </p>
                              )}
                            </div>
                            <div className="text-end">
                              <p className="font-mono text-sm font-semibold tabular-nums text-brand">
                                <CurrencyPrice
                                  amount={bundle.price}
                                  fromCurrency={
                                    businessCurrencies.default_currency
                                  }
                                  displayCurrency={
                                    businessCurrencies.display_currency
                                  }
                                  locale={moneyLocale}
                                />
                              </p>
                              {savings > 0 && (
                                <p className="font-mono text-[11px] tabular-nums text-emerald-700">
                                  {t("menu.bundles.saveLabel")}{" "}
                                  <CurrencyPrice
                                    amount={savings}
                                    fromCurrency={
                                      businessCurrencies.default_currency
                                    }
                                    displayCurrency={
                                      businessCurrencies.display_currency
                                    }
                                    locale={moneyLocale}
                                  />
                                </p>
                              )}
                            </div>
                          </div>
                          {isOrderingEnabled && (
                            <div className="mt-3 flex justify-end">
                              <Button
                                size="sm"
                                color="primary"
                                variant="flat"
                                isDisabled={bundleBlocked}
                                aria-label={t("accessibility.addNamedBundle", {
                                  name: bundle.name,
                                })}
                                onPress={() => addBundleToCart(bundle)}
                              >
                                {addedBundleId === bundle.id
                                  ? t("menu.bundles.addedShort") ||
                                    t("menu.added")
                                  : t("menu.bundles.addBundle") || "Add Bundle"}
                              </Button>
                            </div>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                </div>
              )}
            </section>
          )}

        <GuestMenuViews
          key={`menu-${selectedLanguage}-${menuDisplayCategories.length}-${menuDisplayCategories[0]?.items?.[0]?.name || "empty"}-${viewMode}`}
          categories={menuDisplayCategories}
          business={business}
          tableCode={tableCode}
          currentBill={currentBill}
          selectedLanguage={selectedLanguage}
          defaultCurrency={businessCurrencies.default_currency}
          displayCurrency={businessCurrencies.display_currency}
          viewMode={viewMode}
          activeCategory={activeCategory}
          onAddToCart={addToCart}
          dishToOpen={dishToOpen}
          onDishClosed={closeDishToOpen}
          itemOrderability={itemOrderability}
          onItemClick={(_item: MenuItem) => {
            // Handle item click - could open a modal or navigate to item details
          }}
          isOrderingEnabled={isOrderingEnabled}
          hasActiveFilters={Boolean(activeSearch) || selectedFilters.size > 0}
          onClearFilters={clearAllFilters}
        />
      </div>

      {/* What was ordered and what is being ordered: a solid strip joined to the
          bottom nav, so dishes scroll under one edge and no floating pill sits
          on their "Add" button. */}
      <div
        className={
          orderRows.length > 0 || showCartBar
            ? "fixed inset-x-0 bottom-0 z-40 border-t border-warm-200 bg-warm-50 pb-[calc(var(--guest-nav-height,5.5rem)+var(--cookie-banner-height,0px)+env(safe-area-inset-bottom))]"
            : undefined
        }
      >
        <div ref={orderBarRef} className="flow-root">
          <GuestOrderStrip
            rows={orderRows}
            onDismiss={dismissOrderRow}
            billHref={currentBill ? `/t/${tableCode}/bill` : undefined}
            dishNames={menuItemLookup.byId}
            className="mx-4 mt-2 sm:mx-auto sm:max-w-[39rem]"
          />
          {showCartBar && (
            <>
              <div data-testid="guest-cart-bar">
                <div className="mx-auto w-full max-w-2xl px-4 pt-2 sm:px-6">
                  {quoteError || quoteBlockedLines.length > 0 ? (
                    <p
                      role="alert"
                      className="mb-2 rounded-xl bg-rose-50 px-3 py-2 text-center text-xs font-medium text-rose-800"
                    >
                      {quoteBlockedLines.length > 0
                        ? quoteBlockedMessage
                        : quoteErrorMessage}
                    </p>
                  ) : null}
                  <CartBar onOpen={() => setShowCart(true)}>
                    <span className="inline-flex h-6 min-w-[1.5rem] items-center justify-center rounded-full bg-white/15 px-1.5 font-mono text-xs tabular-nums">
                      {cartItemCount}
                    </span>
                    <span className="flex-1 truncate text-start [@container_(max-width:17rem)]:min-w-[7rem]">
                      {t("menu.viewCart") || "View cart"}
                    </span>
                    <span className="whitespace-nowrap font-mono text-sm tabular-nums">
                      {quotePending ? (
                        <>
                          {t("common.subtotal")}{" "}
                          <CurrencyPrice
                            amount={promotionPreview.baseSubtotal}
                            fromCurrency={businessCurrencies.default_currency}
                            displayCurrency={businessCurrencies.display_currency}
                            locale={moneyLocale}
                          />
                        </>
                      ) : (
                        <CurrencyPrice
                          amount={promotionPreview.finalTotal}
                          fromCurrency={businessCurrencies.default_currency}
                          displayCurrency={businessCurrencies.display_currency}
                          locale={moneyLocale}
                        />
                      )}
                    </span>
                    {quotePending && <Spinner size="sm" color="white" aria-hidden />}
                  </CartBar>
                </div>
              </div>
              <GuestQuoteStatus
                pending={quotePending}
                error={Boolean(quoteError)}
                blocked={quoteBlockedLines.length > 0}
                pendingLabel={t("menu.updatingTotal")}
                errorLabel={quoteErrorMessage}
                blockedLabel={quoteBlockedMessage}
                settledLabel={t("menu.totalUpdated", {
                  amount: fmtCurrency(promotionPreview.finalTotal),
                })}
              />
            </>
          )}
        </div>
      </div>

      {/* Raise a hand — same affordance as the table landing page */}
      <div
        className="mx-auto w-full max-w-2xl px-4 pb-[calc(var(--guest-nav-height,5.5rem)+var(--cookie-banner-height,0px)+env(safe-area-inset-bottom)+var(--guest-order-bar-height,0px)+1rem)] sm:px-6"
      >
        <CallWaiterButton
          tableCode={tableCode}
          businessClosed={isBusinessClosed}
        />
      </div>

      {/* Persistent Navigation */}
      <PersistentGuestNav
        tableCode={tableCode}
        currentBill={currentBill}
        isOrderingEnabled={isOrderingEnabled}
        defaultCurrency={businessCurrencies.default_currency}
        displayCurrency={businessCurrencies.display_currency}
      />

      <BundleChoiceDialog
        bundle={bundleToChoose}
        formatPrice={fmtCurrency}
        onAdd={(choices) => {
          bundleToChoose?.add(choices);
          closeBundleToChoose();
        }}
        onClose={closeBundleToChoose}
      />

      {/* Shopping Cart Modal */}
      <CartModal
        isOpen={showCart}
        onClose={() => {
          setShowCart(false);
          setPriceChanges({});
        }}
        cart={shownCart}
        priceNotices={Object.entries(priceChanges).map(([name, price]) => {
          const line = cart.find((item) => item.name === name);
          return t("menu.priceChanged", {
            name: line ? cartLineName(line) : name,
            price: fmtCurrency(price),
          });
        })}
        businessCurrencies={businessCurrencies}
        promotionPreview={promotionPreview}
        orderLoading={orderLoading}
        quotePending={quotePending}
        quoteError={quoteError}
        quoteErrorMessage={quoteErrorMessage}
        onRetryQuote={refreshQuote}
        quoteValid={quoteValid}
        quoteBlocked={quoteBlockedLines.length > 0}
        quoteBlockedMessage={quoteBlockedMessage}
        unavailableLines={unavailableCartLines}
        onUpdateQuantity={updateCartItemQuantity}
        onSubmitOrder={currentBill ? handleAddItemsToBill : handleCreateBill}
        onClearCart={clearCart}
        t={t}
        tableCode={tableCode}
        appliedPromo={appliedPromo}
        onPromoApplied={(offer) => setAppliedPromo(offer)}
        onPromoRemoved={() => setAppliedPromo(null)}
        country={business.address?.country}
        onFiscalIdentityChange={(value, valid) => {
          fiscalIdentityRef.current = { value, valid };
        }}
      />

      {/* AI Waiter - Only when the backend reports AI is available */}
      {shouldShowAiWaiter(business) && (
        <OptionalWidget name="AiWaiter">
          <AiWaiter
            businessId={business.id}
            businessName={business.name}
            aiName={business.ai_settings?.ai_name}
            waiterMode={business.ai_waiter_mode}
            menuData={safeCategories}
            itemOrderability={itemOrderability}
            // selectedLanguage starts empty and hydrates from storage/geo; fall
            // back to the live guest locale (then English) so the AI-waiter never
            // sends an empty language before the picker resolves (audit H2).
            language={selectedLanguage || currentLanguage || "en"}
            bundles={sellableBundles}
            tableCode={tableCode}
            isOrderingEnabled={isOrderingEnabled}
            onAddToCart={(itemName, price, quantity, notes, metadata) =>
              addFromElsewhere(itemName, price, quantity, notes, {
                itemType: metadata?.itemType || "menu_item",
                menuItemId: metadata?.menuItemId,
                bundleId: metadata?.bundleId,
              })
            }
            hasActiveBill={!!currentBill}
            billItems={
              currentBill?.items.map((i) => ({
                name: i.menu_item?.name || i.name || t("bill.unknownItem"),
                price: i.price,
                quantity: i.quantity,
              })) || []
            }
            currency={businessCurrencies.default_currency}
            triggerSlot={assistantSlot}
          />
        </OptionalWidget>
      )}
    </div>
  );
}

// PG-21: GuestTranslationProvider is seeded by t/[tableCode]/layout.tsx so
// SSR nav labels match hydration. Do not wrap with an empty provider here —
// that would reset messages to English until the client load finishes.
export default function GuestMenuPage() {
  const params = useParams();
  const routeTableCode = getRouteParam(params, "tableCode");
  const scopeKey = menuRouteScopeKey(routeTableCode);
  return (
    <GuestMenuTableScope tableCode={scopeKey}>
      <GuestMenuPageContent />
    </GuestMenuTableScope>
  );
}
