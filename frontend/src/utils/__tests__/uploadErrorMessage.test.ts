import { uploadErrorMessage } from "@/utils/apiError";

const tooLarge = {
  response: {
    status: 400,
    data: {
      code: "image_dimensions_too_large",
      error: "image has too many pixels",
      params: { max_side: 8192, max_megapixels: 33 },
    },
  },
};

it("explains too many pixels in the operator's language", () => {
  expect(uploadErrorMessage(tooLarge, "es-AR", "fallback")).toBe(
    "Esta imagen tiene demasiados píxeles. Usá una de hasta 8192 píxeles por lado y 33 megapíxeles.",
  );
});

it("keeps the previous message for other failures", () => {
  expect(uploadErrorMessage({ response: { data: {} } }, "en", "fallback")).toBe(
    "fallback",
  );
});
