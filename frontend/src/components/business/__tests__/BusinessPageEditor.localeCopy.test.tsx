/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("@/i18n/SimpleTranslationProvider", () => {
  const actual = jest.requireActual("@/i18n/getTranslation");
  return {
    useSimpleLocale: () => ({ locale: "es-AR", setLocale: jest.fn() }),
    getTranslation: actual.getTranslation,
  };
});
const mockToast = { showSuccess: jest.fn(), showError: jest.fn() };
jest.mock("@/contexts/ToastContext", () => ({ useToast: () => mockToast }));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, loading: false }),
}));
jest.mock("@/components/business/DesignCustomization", () => ({
  __esModule: true,
  default: () => <div data-testid="design-panel" />,
}));
jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    business: { getBusinessPlugins: jest.fn().mockResolvedValue({ plugins: [] }) },
  },
}));
jest.mock("@/api/publicBusiness", () => ({
  getBusinessByCustomUrl: jest.fn((_: string, language?: string) => {
    if (language === "es") {
      return Promise.resolve({
        description: "Un restaurante modelo de Payverge con datos operativos reales.",
        welcome_message: "Bienvenidos.",
        about_story: "Un entorno de demostración realista.",
      });
    }
    return Promise.resolve({
      description: "A Payverge showcase restaurant with realistic operational demo data.",
      welcome_message: "Welcome.",
      about_story: "A realistic demo.",
    });
  }),
}));
jest.mock("@/api/business", () => ({
  businessApi: {
    getBusiness: jest.fn().mockResolvedValue({
      name: "Demo Lounge",
      custom_url: "payverge-ai-pro-demo-lounge",
      business_page_enabled: true,
      description: "A Payverge showcase restaurant with realistic operational demo data.",
      welcome_message: "Welcome.",
      about_story: "A realistic demo.",
      design_settings: { primary_color: "#111111" },
    }),
    getBusinessGalleryImages: jest.fn().mockResolvedValue([]),
    getBusinessOperatingHours: jest.fn().mockResolvedValue([]),
    getBusinessSpecialFeatures: jest.fn().mockResolvedValue([]),
    updateBusiness: jest.fn().mockResolvedValue({}),
    updateBusinessOperatingHours: jest.fn().mockResolvedValue({}),
    updateBusinessSpecialFeatures: jest.fn().mockResolvedValue({}),
    updateBusinessGalleryImages: jest.fn().mockResolvedValue({}),
    updateBusinessDesignSettings: jest.fn().mockResolvedValue({}),
  },
  checkCustomURLAvailability: jest.fn().mockResolvedValue({ available: true }),
}));

import BusinessPageEditor from "@/components/business/BusinessPageEditor";
import { getBusinessByCustomUrl } from "@/api/publicBusiness";
import { businessApi } from "@/api/business";

describe("BusinessPageEditor — operator locale copy (#694)", () => {
  it("overlays Spanish public copy for an es-AR operator instead of the English seed", async () => {
    render(<BusinessPageEditor businessId={1} />);
    await waitFor(() => {
      expect(getBusinessByCustomUrl).toHaveBeenCalledWith(
        "payverge-ai-pro-demo-lounge",
        "es-AR",
      );
    });
    await waitFor(() => {
      expect(getBusinessByCustomUrl).toHaveBeenCalledWith(
        "payverge-ai-pro-demo-lounge",
        "es",
      );
    });
    expect(
      await screen.findByDisplayValue(
        /Un restaurante modelo de Payverge/i,
      ),
    ).toBeInTheDocument();
    expect(
      screen.queryByDisplayValue(/A Payverge showcase restaurant/i),
    ).not.toBeInTheDocument();
  });

  it("saves only the copy the operator edited, never the translation shown", async () => {
    render(<BusinessPageEditor businessId={1} />);
    fireEvent.change(await screen.findByDisplayValue("Bienvenidos."), {
      target: { value: "Hola a todos." },
    });
    fireEvent.click(screen.getByRole("button", { name: /Guard/i }));

    await waitFor(() => expect(businessApi.updateBusiness).toHaveBeenCalled());
    const payload = (businessApi.updateBusiness as jest.Mock).mock.calls.at(
      -1,
    )[1];
    expect(payload.welcome_message).toBe("Hola a todos.");
    expect(payload).not.toHaveProperty("description");
    expect(payload).not.toHaveProperty("about_story");
  });
  it("saves the original text again when the operator undoes a saved edit", async () => {
    const updateBusiness = businessApi.updateBusiness as jest.Mock;
    updateBusiness.mockClear();
    render(<BusinessPageEditor businessId={1} />);

    const originals = {
      description: "Un restaurante modelo de Payverge con datos operativos reales.",
      welcome_message: "Bienvenidos.",
      about_story: "Un entorno de demostración realista.",
    };
    const save = async (calls: number) => {
      fireEvent.click(screen.getByRole("button", { name: /Guard/i }));
      await waitFor(() => expect(updateBusiness).toHaveBeenCalledTimes(calls));
      await waitFor(() =>
        expect(mockToast.showSuccess).toHaveBeenCalledTimes(calls),
      );
      return updateBusiness.mock.calls[calls - 1][1];
    };

    mockToast.showSuccess.mockClear();
    let calls = 0;
    for (const [field, original] of Object.entries(originals)) {
      fireEvent.change(await screen.findByDisplayValue(original), {
        target: { value: `Nuevo ${field}` },
      });
      expect((await save(++calls))[field]).toBe(`Nuevo ${field}`);

      fireEvent.change(screen.getByDisplayValue(`Nuevo ${field}`), {
        target: { value: original },
      });
      expect((await save(++calls))[field]).toBe(original);
    }
  });

  it("still withholds the translation after a failed save", async () => {
    const updateBusiness = businessApi.updateBusiness as jest.Mock;
    updateBusiness.mockClear();
    mockToast.showError.mockClear();
    updateBusiness.mockRejectedValueOnce(new Error("offline"));
    render(<BusinessPageEditor businessId={1} />);

    fireEvent.change(await screen.findByDisplayValue("Bienvenidos."), {
      target: { value: "Hola a todos." },
    });
    fireEvent.click(screen.getByRole("button", { name: /Guard/i }));
    await waitFor(() => expect(mockToast.showError).toHaveBeenCalled());

    fireEvent.change(screen.getByDisplayValue("Hola a todos."), {
      target: { value: "Bienvenidos." },
    });
    fireEvent.click(screen.getByRole("button", { name: /Guard/i }));
    await waitFor(() => expect(updateBusiness).toHaveBeenCalledTimes(2));
    expect(updateBusiness.mock.calls[1][1]).not.toHaveProperty(
      "welcome_message",
    );
  });
});
