import type { Metadata } from "next";
import NotFoundClient from "@/app/NotFoundClient";
import {
  getNotFoundCopy,
  getNotFoundMetadata,
} from "@/i18n/notFoundPage.server";

export function generateMetadata(): Promise<Metadata> {
  return getNotFoundMetadata("table");
}

export default async function MenuNotFound() {
  return <NotFoundClient copy={await getNotFoundCopy("table")} />;
}
