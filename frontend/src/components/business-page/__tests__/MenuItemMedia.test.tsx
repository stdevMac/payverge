/** @jest-environment jsdom */
/* eslint-disable @next/next/no-img-element */
import { fireEvent, render } from "@testing-library/react";
import MenuItemMedia from "../MenuItemMedia";

const mockOnErrorProps: unknown[] = [];

jest.mock("next/image", () => {
  const React = jest.requireActual("react");
  // forwardRef: the component attaches a ref to detect already-cached images.
  const MockNextImage = React.forwardRef((props: any, ref: any) => {
    const { fill } = props;
    mockOnErrorProps.push(props.onError);
    const imageProps = { ...props };
    delete imageProps.fill;
    delete imageProps.priority;
    delete imageProps.unoptimized;
    return <img {...imageProps} ref={ref} alt={props.alt ?? ""} data-fill={String(!!fill)} />;
  });
  MockNextImage.displayName = "MockNextImage";
  return { __esModule: true, default: MockNextImage };
});

describe("MenuItemMedia", () => {
  test("renders next/image with fill inside aspect-[4/3] when images are present", () => {
    const { container } = render(<MenuItemMedia images={["/a.jpg"]} alt="dish" />);
    const wrapper = container.firstElementChild as HTMLElement;
    expect(wrapper.className).toMatch(/aspect-\[4\/3\]/);
    expect(wrapper.className).toMatch(/relative/);
    const img = wrapper.querySelector("img[data-fill='true']");
    expect(img).toBeTruthy();
  });

  test("gives up on every broken image and ends on the placeholder", () => {
    const { container, getByText } = render(
      <MenuItemMedia images={["/a.jpg", "/b.jpg"]} alt="dish" noMediaLabel="No image" />,
    );
    const shown = () => container.querySelector("img[data-fill='true']");
    expect(shown()).toHaveAttribute("src", "/a.jpg");
    fireEvent.error(shown()!);
    expect(shown()).toHaveAttribute("src", "/b.jpg");
    fireEvent.error(shown()!);
    expect(shown()).toBeNull();
    expect(getByText("No image")).toBeInTheDocument();
  });

  test("keeps the same onError handler across renders", () => {
    const { container, rerender } = render(<MenuItemMedia images={["/a.jpg"]} alt="x" />);
    expect(container.querySelector("img")).toBeTruthy();
    const first = mockOnErrorProps.at(-1);
    rerender(<MenuItemMedia images={["/a.jpg"]} alt="y" />);
    expect(mockOnErrorProps.at(-1)).toBe(first);
  });

  test("renders MenuItemNoMediaHeader when images is empty", () => {
    const { container, getByText } = render(<MenuItemMedia images={[]} alt="dish" noMediaLabel="No image" />);
    expect(getByText("No image")).toBeInTheDocument();
    expect(container.querySelector("[data-fill='true']")).toBeNull();
  });
});
