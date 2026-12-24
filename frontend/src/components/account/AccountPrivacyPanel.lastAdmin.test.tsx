/** @jest-environment jsdom */
import { fireEvent, render, screen } from "@testing-library/react";
import { requestAccountDeletion } from "@/api/users/account";
import { messages } from "@/i18n/getTranslation";
import { AccountPrivacyPanel } from "./AccountPrivacyPanel";

jest.mock("@/api/users/account", () => ({
  downloadAccountExport: jest.fn(),
  requestAccountDeletion: jest.fn(),
}));

const copy = messages.en.account.privacy;

describe("account deletion refused", () => {
  beforeEach(() => jest.spyOn(console, "error").mockImplementation(() => {}));
  afterEach(() => jest.restoreAllMocks());

  it.each([
    ["last_platform_admin", copy.modalLastAdminError],
    ["other", copy.modalError],
  ])("%s", async (code, message) => {
    (requestAccountDeletion as jest.Mock).mockRejectedValueOnce({
      isAxiosError: true,
      response: { status: 409, data: { code } },
    });
    render(<AccountPrivacyPanel accountIdentifier="admin@example.com" />);
    fireEvent.click(screen.getByRole("button", { name: copy.deleteButton }));
    fireEvent.change(await screen.findByLabelText(copy.modalConfirmLabel), {
      target: { value: "admin@example.com" },
    });
    fireEvent.click(screen.getByRole("button", { name: copy.modalConfirm }));
    expect(await screen.findByText(message)).toBeInTheDocument();
  });
});
