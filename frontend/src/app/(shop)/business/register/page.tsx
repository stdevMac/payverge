"use client";

import React, {
  Suspense,
  useCallback,
  useEffect,
  useRef,
  useState,
} from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { Button, Input, SelectItem } from "@nextui-org/react";
import { ArrowLeft } from "lucide-react";
import { useAccount } from "wagmi";
import {
  createBusiness,
  getMyBusinesses,
  type CreateBusinessRequest,
} from "@/api/business";
import { getUserProfile } from "@/api/users/profile";
import { AuthModal } from "@/components/auth/AuthModal";
import { RouteLoadingFallback } from "@/components/ui/AsyncState";
import { LabelledSelect } from "@/components/ui/LabelledSelect";
import { usePageTracking, useClickTracking } from "@/hooks/useAnalytics";
import { useInstance } from "@/hooks/useInstance";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { getLocaleDisplayName, guestLocales } from "@/i18n/localeRegistry";
import { UserInterface as User } from "@/interface/users/users-interface";
import {
  safeActivationToken,
  trackOptionalActivationEvent,
} from "@/lib/analytics/activationEvents";
import {
  getDefaultsForCountry,
  menuLanguageForCountry,
  unsupportedLocalCurrency,
} from "@/lib/geoDefaults";
import { randomUUID } from "@/lib/randomUUID";
import { useAuth } from "@/providers/HybridAuthProvider";
import { useUserStore } from "@/store/useUserStore";
import {
  getBusinessDashboardPath,
  getBusinessFirstValuePath,
} from "@/utils/businessUrl";
import { isApiNetworkError } from "@/utils/apiError";
import { localizedErrorMessage } from "@/utils/localizedError";
import { getSearchParam } from "@/utils/nextRouteParams";
import { timezoneCity } from "@/utils/timezones";
import { BusinessTypeChips } from "./_BusinessTypeChips";
import { CountryField } from "./_CountryField";
import { currencyLabel, guessCountry, venueTimeZone } from "./_placeGuess";
import {
  buildRegistrationDraft,
  splitRegistrationDraft,
  REGISTRATION_DRAFT_STORAGE_KEY,
} from "./_registrationDraft";
import { missingFields, type RegistrationField } from "./_stepValidation";

const STORAGE_KEY = REGISTRATION_DRAFT_STORAGE_KEY;
const WORKSPACE_IDEMPOTENCY_STORAGE_KEY =
  "payverge_workspace_creation_idempotency";
// Set while the sign-up dialog that the main button opened is up. Google leaves
// the page, so this is how the form knows on return that it was submitted.
const AWAITING_ACCOUNT_KEY = "payverge_register_awaiting_account";

const inputClassNames = {
  inputWrapper: "h-14 border-2 bg-white",
  label: "font-medium",
};
const quietButton =
  "inline-flex min-h-11 items-center justify-center rounded-md px-2 text-sm font-medium text-ink-700 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand";

function workspaceIdempotencyKeyForPayload(
  payload: CreateBusinessRequest,
): string {
  const canonicalPayload = JSON.stringify(payload);
  try {
    const saved = localStorage.getItem(WORKSPACE_IDEMPOTENCY_STORAGE_KEY);
    if (saved) {
      const parsed = JSON.parse(saved) as { key?: string; payload?: string };
      if (parsed.key && parsed.payload === canonicalPayload) return parsed.key;
    }
    const key = randomUUID();
    localStorage.setItem(
      WORKSPACE_IDEMPOTENCY_STORAGE_KEY,
      JSON.stringify({ key, payload: canonicalPayload }),
    );
    return key;
  } catch {
    return randomUUID();
  }
}

function setAwaitingAccount(waiting: boolean): void {
  try {
    if (waiting) sessionStorage.setItem(AWAITING_ACCOUNT_KEY, "1");
    else sessionStorage.removeItem(AWAITING_ACCOUNT_KEY);
  } catch {
    // Storage unavailable: Google sign-in returns to a plain form.
  }
}

/** Fills the user store for a session whose profile is not in it yet. */
function useStoredUser(): User | null {
  const { address, isConnected } = useAccount();
  const { user } = useUserStore();
  const { isOAuthUser, isWeb3User, oauthData, isLoading, isInitialized } =
    useAuth();

  useEffect(() => {
    if (!isInitialized || isLoading || user) return;
    const placeholder = (fields: Partial<User>): User => ({
      username: "",
      email: "",
      address: "",
      role: "user",
      joined_at: new Date().toISOString(),
      language_selected: "en",
      notifications: [],
      ...fields,
    });

    if (isOAuthUser && oauthData?.email) {
      useUserStore.getState().setUser(
        placeholder({
          username: oauthData.email.split("@")[0] || "",
          email: oauthData.email,
          role: oauthData.role || "user",
        }),
      );
      return;
    }
    if (isWeb3User && isConnected && address) {
      void getUserProfile(address)
        .catch(() => null)
        .then((profile) =>
          useUserStore
            .getState()
            .setUser(
              profile || placeholder({ address: address.toLowerCase() }),
            ),
        );
    }
  }, [
    isInitialized,
    isLoading,
    isOAuthUser,
    isWeb3User,
    oauthData,
    isConnected,
    address,
    user,
  ]);

  return user;
}

type AuthDialog = {
  tab: "signin" | "signup";
  revealInvite?: boolean;
  /** The main button opened it, so create the restaurant right after. */
  thenCreate?: boolean;
};

function BusinessRegisterPageInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const registrationStartedAtRef = useRef(Date.now());
  const user = useStoredUser();
  const { isOAuthUser, isWeb3User, oauthData, isLoading, isInitialized } =
    useAuth();
  const { instance } = useInstance();
  const { locale } = useSimpleLocale();

  const ready = isInitialized && !isLoading;
  // A bare wallet connection is not a session: both flags need one.
  const isAuthenticated = isOAuthUser || isWeb3User;

  const translate = (fullKey: string): string => {
    const result = getTranslation(fullKey, locale);
    return Array.isArray(result) ? result[0] || fullKey : (result as string);
  };
  const t = (key: string): string => translate(`businessRegister.${key}`);

  usePageTracking();
  const trackClick = useClickTracking();

  const creatingRef = useRef(false);
  const [creating, setCreating] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [submitted, setSubmitted] = useState(false);
  const [countryTouched, setCountryTouched] = useState(false);
  // "press": the button was pressed before the session was known.
  // "account": the dialog the button opened has signed the visitor in.
  // "check": it waits to hear whether the account has a restaurant already.
  const [pending, setPending] = useState<"press" | "account" | "check" | null>(
    null,
  );
  // Known not to have a restaurant yet, or asked for another one with ?new=1.
  const [mayCreate, setMayCreate] = useState(false);
  const [checkFailed, setCheckFailed] = useState(false);
  const [checkAttempt, setCheckAttempt] = useState(0);
  const [authOpen, setAuthOpen] = useState(false);
  const [authDialog, setAuthDialog] = useState<AuthDialog>({ tab: "signup" });
  const [cameBackSignedIn, setCameBackSignedIn] = useState(false);
  const [editingContact, setEditingContact] = useState(false);
  const [typedContact, setTypedContact] = useState({
    owner_name: false,
    email: false,
  });
  const [formData, setFormData] = useState<CreateBusinessRequest>({
    owner_name: "",
    name: "",
    logo: "",
    email: "",
    address: {
      street: "",
      city: "",
      state: "",
      postal_code: "",
      country: "",
    },
    // Payout wallets are set in Settings. This form does not show them, so a
    // connected browser wallet must never fill them in silently.
    settlement_address: "",
    tipping_address: "",
    tax_rate: 0,
    service_fee_rate: 0,
    tax_inclusive: false,
    service_inclusive: false,
    business_page_enabled: true,
    show_reviews: true,
    google_reviews_enabled: false,
    counter_enabled: false,
    business_type: "",
  });

  const headingRef = useRef<HTMLHeadingElement>(null);
  const submitRef = useRef<HTMLButtonElement>(null);
  const errorRef = useRef<HTMLParagraphElement>(null);
  const nameRef = useRef<HTMLInputElement>(null);
  const typeRef = useRef<HTMLInputElement>(null);
  const countryRef = useRef<HTMLInputElement>(null);
  const ownerNameRef = useRef<HTMLInputElement>(null);
  const emailRef = useRef<HTMLInputElement>(null);

  // Contact details come from the account until someone types their own.
  const contact = {
    owner_name:
      formData.owner_name ||
      (isAuthenticated && !typedContact.owner_name ? user?.username : "") ||
      "",
    email:
      formData.email ||
      (isAuthenticated && !typedContact.email
        ? oauthData?.email || user?.email
        : "") ||
      "",
  };
  const registration = { ...formData, ...contact };
  const country = (formData.address.country || "").trim();
  // Follows the country until someone picks one.
  const menuLanguage =
    formData.default_language || menuLanguageForCountry(country, locale);
  const missing = missingFields(registration, { signedIn: isAuthenticated });
  const isMissing = (field: RegistrationField) =>
    submitted && missing.includes(field);
  const showContactFields =
    editingContact ||
    missing.includes("owner_name") ||
    missing.includes("email");

  // MIN-3: an owner who already has a restaurant belongs on its dashboard.
  // ?new=1 adds another one; the demo restaurant does not count.
  useEffect(() => {
    if (!ready || !isAuthenticated) return;
    if (getSearchParam(searchParams, "new") === "1") {
      setMayCreate(true);
      return;
    }
    let cancelled = false;
    void getMyBusinesses()
      .then((businesses) => {
        const own = businesses?.find((business) => !business.is_demo);
        if (cancelled || creatingRef.current) return;
        if (own) router.replace(getBusinessDashboardPath(own));
        else setMayCreate(true);
      })
      .catch(() => {
        // Unknown is not "none": creating now could add a second restaurant.
        if (cancelled) return;
        setCheckFailed(true);
        setPending(null);
      });
    return () => {
      cancelled = true;
    };
  }, [ready, isAuthenticated, router, searchParams, checkAttempt]);

  // The way back leads to the operator dashboard ("/" is a venue page now).
  // #720: Spanish operators keep their locale via ?lang=, which proxy.ts
  // honours on operator routes. The dashboard sends an owner without a
  // restaurant here, so ?venues=all keeps the link from coming straight back.
  const homeQuery = new URLSearchParams({
    ...(mayCreate && { venues: "all" }),
    ...(locale !== "en" && { lang: locale.toLowerCase() }),
  }).toString();
  const homeHref = homeQuery ? `/dashboard?${homeQuery}` : "/dashboard";

  const checkAgain = () => {
    setCheckFailed(false);
    setCheckAttempt((attempt) => attempt + 1);
  };

  // Restore the saved draft once, on mount, so browser navigation cannot replay
  // an old draft over later edits.
  useEffect(() => {
    try {
      const saved = localStorage.getItem(STORAGE_KEY);
      if (!saved) return;
      const { address: draftAddress, ...draftFields } = splitRegistrationDraft(
        JSON.parse(saved),
      );
      setFormData((prev) => ({
        ...prev,
        ...draftFields,
        address: { ...prev.address, ...draftAddress },
      }));
    } catch {
      // Private browsing or storage unavailable — ignore
    }
  }, []);

  // Preselect a country (#912). Declared after the restore so it runs second,
  // and again once the page language settles. It reads the live state, so a
  // restored country wins, and `countryTouched` means someone chose or cleared
  // the field themselves.
  useEffect(() => {
    if (countryTouched) return;
    const guess = guessCountry(locale);
    if (!guess) return;
    setFormData((prev) =>
      (prev.address.country || "").trim()
        ? prev
        : { ...prev, address: { ...prev.address, country: guess } },
    );
  }, [locale, countryTouched]);

  useEffect(() => {
    try {
      localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify(buildRegistrationDraft({ formData })),
      );
    } catch {
      // Ignore storage errors
    }
  }, [formData]);

  const setField = (
    field:
      "name" | "owner_name" | "email" | "business_type" | "default_language",
    value: string,
  ) => setFormData((prev) => ({ ...prev, [field]: value }));

  const setAddress = (field: "country" | "city", value: string) =>
    setFormData((prev) => ({
      ...prev,
      address: { ...prev.address, [field]: value },
    }));

  const setContact = (field: "owner_name" | "email", value: string) => {
    // Keep the fields open while someone types in them.
    setEditingContact(true);
    setTypedContact((prev) => ({ ...prev, [field]: true }));
    setField(field, value);
  };

  const openAuth = (dialog: AuthDialog) => {
    setPending(null);
    setAwaitingAccount(Boolean(dialog.thenCreate));
    setAuthDialog(dialog);
    setAuthOpen(true);
  };

  const closeAuth = () => {
    setAwaitingAccount(false);
    setAuthOpen(false);
  };

  const createRestaurant = async () => {
    if (creatingRef.current) return;
    creatingRef.current = true;
    setCreating(true);
    setError(null);

    trackClick("registration-submit", "form", "workspace");
    void trackOptionalActivationEvent("registration_started", {
      locale: safeActivationToken(locale || "en", "en"),
      device_class:
        window.innerWidth < 768
          ? "mobile"
          : window.innerWidth < 1024
            ? "tablet"
            : "desktop",
      elapsed_ms: Math.max(0, Date.now() - registrationStartedAtRef.current),
    }).catch(() => undefined);

    try {
      const { currency } = getDefaultsForCountry(country);
      const businessRequest: CreateBusinessRequest = {
        ...registration,
        default_currency: currency,
        display_currency: currency,
        timezone: venueTimeZone(country),
        default_language: menuLanguage,
        source_language: menuLanguage,
        // Tickets are read by staff, so they follow the dashboard language.
        print_language: locale || "en",
        counter_count: 3,
        counter_prefix: "C",
      };
      const business = await createBusiness(businessRequest, {
        idempotencyKey: workspaceIdempotencyKeyForPayload(businessRequest),
      });
      try {
        localStorage.removeItem(STORAGE_KEY);
        localStorage.removeItem(WORKSPACE_IDEMPOTENCY_STORAGE_KEY);
        sessionStorage.removeItem("pendingRegistration");
      } catch {}
      router.push(getBusinessFirstValuePath(business));
    } catch (workspaceError) {
      creatingRef.current = false;
      setError(
        isApiNetworkError(workspaceError)
          ? translate("authModal.networkError")
          : localizedErrorMessage(workspaceError, locale),
      );
      setCreating(false);
    }
  };

  const submit = () => {
    setSubmitted(true);
    setError(null);
    if (missing.length > 0) {
      const target = {
        name: nameRef,
        business_type: typeRef,
        country: countryRef,
        owner_name: ownerNameRef,
        email: emailRef,
      }[missing[0]];
      target.current?.focus();
      return;
    }
    if (!ready) {
      setPending("press");
      return;
    }
    if (!isAuthenticated) {
      openAuth({ tab: "signup", thenCreate: true });
      return;
    }
    if (!mayCreate) {
      if (checkFailed) checkAgain();
      setPending("check");
      return;
    }
    void createRestaurant();
  };

  // Finish a submit that had to wait for the session.
  const submitLatest = useRef(submit);
  submitLatest.current = submit;
  useEffect(() => {
    if (!pending || !ready) return;
    // Someone may have signed in to an account that has a restaurant already:
    // that one opens instead of a second one being published.
    if (pending !== "press" && !(isAuthenticated && mayCreate)) return;
    setPending(null);
    submitLatest.current();
  }, [pending, ready, isAuthenticated, mayCreate]);

  useEffect(() => {
    if (error) errorRef.current?.focus();
  }, [error]);

  // Back from Google: say so, and leave the last press to the person.
  useEffect(() => {
    if (!ready || !isAuthenticated) return;
    try {
      if (!sessionStorage.getItem(AWAITING_ACCOUNT_KEY)) return;
    } catch {
      return;
    }
    if (authOpen || pending) return;
    setAwaitingAccount(false);
    setCameBackSignedIn(true);
  }, [ready, isAuthenticated, authOpen, pending]);
  useEffect(() => {
    if (cameBackSignedIn) submitRef.current?.focus();
  }, [cameBackSignedIn]);

  // Without an invite there is nothing to fill in yet: say so before the form.
  const mode = instance?.registration_mode;
  const hasInvite = Boolean(getSearchParam(searchParams, "invite_code"));
  const needsAccountFirst =
    !isAuthenticated &&
    (mode === "closed" || (mode === "invite" && !hasInvite));

  const wasGated = useRef(false);
  useEffect(() => {
    if (wasGated.current && !needsAccountFirst) headingRef.current?.focus();
    wasGated.current = needsAccountFirst && ready;
  }, [needsAccountFirst, ready]);

  const handleSubmit = useCallback((event: React.FormEvent) => {
    event.preventDefault();
    submitLatest.current();
  }, []);

  const localCurrency = unsupportedLocalCurrency(country);
  const trimmedName = formData.name.trim();
  const creatingLabel = t("messages.creating").replace("{name}", trimmedName);
  const headingClass =
    "font-title text-3xl text-warm-950 sm:text-4xl outline-none [text-wrap:balance]";

  let content: React.ReactNode;
  if (needsAccountFirst && !ready) {
    content = <RouteLoadingFallback />;
  } else if (needsAccountFirst) {
    const closed = mode === "closed";
    content = (
      <div className="space-y-6">
        <div>
          <h1 className={headingClass}>
            {translate(
              closed
                ? "authModal.registrationClosedTitle"
                : "authModal.inviteOnlyTitle",
            )}
          </h1>
          <p className="mt-3 text-base leading-relaxed text-ink-700">
            {translate(
              closed
                ? "authModal.registrationClosedBody"
                : "authModal.inviteOnlyBody",
            )}
          </p>
        </div>
        <div className="flex flex-col items-stretch gap-2">
          <Button
            onPress={() => openAuth({ tab: "signin" })}
            size="lg"
            className="h-12 rounded-full bg-brand font-semibold text-white hover:bg-brand-dark"
          >
            {translate("authModal.signInInstead")}
          </Button>
          {!closed && (
            <button
              type="button"
              className={quietButton}
              onClick={() => openAuth({ tab: "signup", revealInvite: true })}
            >
              {translate("authModal.haveInviteCode")}
            </button>
          )}
        </div>
      </div>
    );
  } else {
    content = (
      <form
        onSubmit={handleSubmit}
        noValidate
        aria-busy={creating}
        className="space-y-6"
      >
        <div>
          <h1 ref={headingRef} tabIndex={-1} className={headingClass}>
            {t("businessInfo.title")}
          </h1>
          <p className="mt-3 text-sm leading-relaxed text-ink-600">
            {t("trustMessages")}
          </p>
        </div>

        {cameBackSignedIn && (
          <p
            role="status"
            className="rounded-xl bg-brand/10 px-4 py-3 text-sm text-ink-800 [overflow-wrap:anywhere]"
          >
            {t("messages.signedInAs").replace("{email}", contact.email)}
          </p>
        )}

        <fieldset disabled={creating} className="min-w-0 space-y-6">
          <Input
            ref={nameRef}
            label={t("businessInfo.fields.name.label")}
            placeholder={t("businessInfo.fields.name.placeholder")}
            autoComplete="organization"
            value={formData.name}
            onChange={(e) => setField("name", e.target.value)}
            isRequired
            validationBehavior="aria"
            isInvalid={isMissing("name")}
            errorMessage={
              isMissing("name") ? t("businessInfo.fields.name.required") : ""
            }
            variant="bordered"
            size="lg"
            classNames={inputClassNames}
          />

          <BusinessTypeChips
            label={t("businessInfo.fields.businessType.label")}
            value={formData.business_type || ""}
            onChange={(value) => setField("business_type", value)}
            error={
              isMissing("business_type")
                ? t("businessInfo.fields.businessType.required")
                : undefined
            }
            optionLabel={t}
            firstRef={typeRef}
          />

          <div className="space-y-2">
            <CountryField
              inputRef={countryRef}
              value={country}
              onChange={(code) => {
                setCountryTouched(true);
                setAddress("country", code);
              }}
              showMissing={submitted}
              isDisabled={creating}
              locale={locale}
              t={t}
            />
            <p
              aria-live="polite"
              data-testid="register-place-hint"
              className="text-sm leading-relaxed text-ink-600"
            >
              {country && (
                <>
                  {localCurrency &&
                    `${t("businessInfo.unsupportedCurrency").replace(
                      "{localCurrency}",
                      currencyLabel(localCurrency, locale),
                    )} `}
                  {t(
                    localCurrency
                      ? "businessInfo.timeHint"
                      : "businessInfo.localeHint",
                  )
                    .replace(
                      "{currency}",
                      currencyLabel(
                        getDefaultsForCountry(country).currency,
                        locale,
                      ),
                    )
                    .replace("{city}", timezoneCity(venueTimeZone(country)))}
                </>
              )}
            </p>
          </div>

          <LabelledSelect
            label={t("businessInfo.fields.menuLanguage.label")}
            description={t("businessInfo.fields.menuLanguage.description")}
            selectedKeys={[menuLanguage]}
            onChange={(e) => setField("default_language", e.target.value)}
            disallowEmptySelection
            isDisabled={creating}
            variant="bordered"
            size="lg"
            classNames={{
              trigger: inputClassNames.inputWrapper,
              label: inputClassNames.label,
            }}
          >
            {guestLocales.map((code) => (
              <SelectItem key={code}>{getLocaleDisplayName(code)}</SelectItem>
            ))}
          </LabelledSelect>

          <Input
            label={t("businessInfo.fields.city.label")}
            placeholder={t("businessInfo.fields.city.placeholder")}
            autoComplete="address-level2"
            value={formData.address.city || ""}
            onChange={(e) => setAddress("city", e.target.value)}
            variant="bordered"
            size="lg"
            classNames={inputClassNames}
          />

          {isAuthenticated && (
            <section
              aria-labelledby="register-contact-title"
              className="border-t border-warm-200 pt-4"
            >
              <div className="flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <h2
                    id="register-contact-title"
                    className="text-sm font-medium text-ink-800"
                  >
                    {t("businessInfo.contact.title")}
                  </h2>
                  {!showContactFields && (
                    <p className="text-sm text-ink-600 [overflow-wrap:anywhere]">
                      {contact.owner_name} · {contact.email}
                    </p>
                  )}
                </div>
                {!showContactFields && (
                  <button
                    type="button"
                    className={quietButton}
                    aria-describedby="register-contact-title"
                    onClick={() => setEditingContact(true)}
                  >
                    {t("businessInfo.contact.edit")}
                  </button>
                )}
              </div>
              {showContactFields && (
                <div className="mt-4 space-y-4">
                  <Input
                    ref={ownerNameRef}
                    label={t("businessInfo.fields.ownerName.label")}
                    placeholder={t("businessInfo.fields.ownerName.placeholder")}
                    autoComplete="name"
                    value={contact.owner_name}
                    onChange={(e) => setContact("owner_name", e.target.value)}
                    isRequired
                    validationBehavior="aria"
                    isInvalid={isMissing("owner_name")}
                    errorMessage={
                      isMissing("owner_name")
                        ? t("businessInfo.fields.ownerName.required")
                        : ""
                    }
                    variant="bordered"
                    size="lg"
                    classNames={inputClassNames}
                  />
                  <Input
                    ref={emailRef}
                    label={t("businessInfo.fields.email.label")}
                    placeholder={t("businessInfo.fields.email.placeholder")}
                    type="email"
                    autoComplete="email"
                    value={contact.email}
                    onChange={(e) => setContact("email", e.target.value)}
                    isRequired
                    validationBehavior="aria"
                    isInvalid={isMissing("email")}
                    errorMessage={
                      isMissing("email")
                        ? t(
                            contact.email.trim()
                              ? "errors.invalidEmail"
                              : "businessInfo.fields.email.required",
                          )
                        : ""
                    }
                    variant="bordered"
                    size="lg"
                    classNames={inputClassNames}
                  />
                </div>
              )}
            </section>
          )}
        </fieldset>

        <div className="space-y-3 border-t border-warm-200 pt-5">
          {/* business_page_enabled is on by default: say so before the create
              button, since "/" can serve the venue right away. */}
          <p
            className="text-sm leading-relaxed text-ink-600"
            data-testid="register-publish-notice"
          >
            {t("publishNotice")}
          </p>
          {error && (
            <p
              ref={errorRef}
              role="alert"
              tabIndex={-1}
              className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-800 outline-none focus-visible:ring-2 focus-visible:ring-rose-400"
            >
              {error}
            </p>
          )}
          {checkFailed && (
            <div
              role="alert"
              className="flex flex-col items-start gap-1 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-800"
            >
              <p>{t("messages.checkFailed")}</p>
              <button
                type="button"
                onClick={checkAgain}
                className="inline-flex min-h-11 items-center rounded-md font-medium underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-rose-400"
              >
                {t("messages.tryAgain")}
              </button>
            </div>
          )}
          <Button
            ref={submitRef}
            type="submit"
            isLoading={
              creating ||
              pending === "press" ||
              pending === "check" ||
              (pending === "account" && isAuthenticated)
            }
            size="lg"
            data-testid="register-primary-cta"
            className="h-auto min-h-12 w-full whitespace-normal rounded-full bg-brand px-8 py-2 font-semibold text-white hover:bg-brand-dark"
          >
            {creating
              ? creatingLabel
              : t(
                  ready && !isAuthenticated
                    ? "navigation.createAccount"
                    : "navigation.submit",
                )}
          </Button>
          <p role="status" className="sr-only">
            {creating ? creatingLabel : ""}
          </p>
          {ready && !isAuthenticated && (
            <div className="flex justify-center">
              <button
                type="button"
                className={quietButton}
                onClick={() => openAuth({ tab: "signin" })}
              >
                {t("navigation.haveAccount")}
              </button>
            </div>
          )}
        </div>
      </form>
    );
  }

  return (
    <>
      <AuthModal
        isOpen={authOpen}
        onClose={closeAuth}
        defaultTab={authDialog.tab}
        revealInvite={authDialog.revealInvite}
        initialEmail={formData.email || ""}
        redirectUrl="/business/register"
        onSuccess={() => {
          closeAuth();
          setError(null);
          if (authDialog.thenCreate) setPending("account");
        }}
      />

      <div className="min-h-screen border-t border-warm-200 bg-warm-50">
        <div className="mx-auto max-w-xl px-4 pb-4 pt-[4.5rem] sm:px-6 sm:pb-8 sm:pt-20 md:pt-24">
          <Link
            href={homeHref}
            className="mb-2 inline-flex min-h-11 items-center gap-1.5 rounded-md px-1 text-sm font-medium text-ink-600 transition-colors hover:text-ink-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand"
          >
            <ArrowLeft size={16} aria-hidden />
            {t("messages.backToDashboard")}
          </Link>
          <div className="rounded-2xl border border-warm-200 bg-white p-5 shadow-sm shadow-warm-950/[0.04] sm:p-8">
            {content}
          </div>
        </div>
      </div>
    </>
  );
}

export default function BusinessRegisterPage() {
  return (
    <Suspense fallback={<RouteLoadingFallback />}>
      <BusinessRegisterPageInner />
    </Suspense>
  );
}
