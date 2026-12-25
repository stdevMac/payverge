import { Metadata } from "next";
import StaffHomeLoader from "./StaffHomeLoader";

export const metadata: Metadata = {
  title: "Staff — Payverge",
  robots: { index: false, follow: false },
};

export default function StaffHomePage() {
  return <StaffHomeLoader />;
}
