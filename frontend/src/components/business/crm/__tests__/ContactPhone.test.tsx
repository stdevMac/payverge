/** @jest-environment jsdom */
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { ContactPhone } from "../ContactPhone";
import { businessCRMAPI, type CustomerBusiness } from "@/api/crm";

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/api/crm", () => ({
  businessCRMAPI: { updateCustomerContactPhone: jest.fn() },
}));
const update = businessCRMAPI.updateCustomerContactPhone as jest.Mock;

const t = (key: string) =>
  key === "phoneFromGuest" ? "From the guest: {phone}" : key;

function show(link: Partial<CustomerBusiness>, canWrite = true) {
  const onSaved = jest.fn();
  render(
    <ContactPhone
      businessId={42}
      customer={{ id: 7, ...link } as CustomerBusiness}
      canWrite={canWrite}
      t={t}
      onSaved={onSaved}
    />,
  );
  return onSaved;
}

describe("ContactPhone", () => {
  beforeEach(() => jest.clearAllMocks());

  it("shows the venue's number, and the guest's when it is another one", () => {
    show({
      contact_phone: "600 111",
      customer: { phone: "700 222" } as CustomerBusiness["customer"],
    });
    expect(screen.getByText("600 111")).toBeInTheDocument();
    expect(screen.getByText("From the guest: 700 222")).toBeInTheDocument();
  });

  it("saves a number typed for a guest without one", async () => {
    update.mockResolvedValue({});
    const onSaved = show({});
    fireEvent.click(screen.getByRole("button", { name: "addPhone" }));
    fireEvent.change(screen.getByLabelText("phone"), {
      target: { value: " 600 333 " },
    });
    fireEvent.click(screen.getByRole("button", { name: "save" }));
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith("600 333"));
    expect(update).toHaveBeenCalledWith(42, 7, "600 333");
  });

  it("keeps what was typed when the save fails", async () => {
    update.mockRejectedValue(new Error("down"));
    const onSaved = show({ contact_phone: "600 111" });
    fireEvent.click(screen.getByRole("button", { name: "editPhone" }));
    fireEvent.change(screen.getByLabelText("phone"), {
      target: { value: "600 444" },
    });
    fireEvent.click(screen.getByRole("button", { name: "save" }));
    await waitFor(() => expect(update).toHaveBeenCalled());
    await waitFor(() =>
      expect(screen.getByLabelText("phone")).toHaveValue("600 444"),
    );
    expect(onSaved).not.toHaveBeenCalled();
  });

  it("offers no edit without the write permission", () => {
    show({ contact_phone: "600 111" }, false);
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});
