import { Slot } from "@radix-ui/react-slot";
import type { ButtonHTMLAttributes, ReactNode } from "react";

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  asChild?: boolean;
  variant?: "default" | "quiet";
  children: ReactNode;
};

export function Button({
  asChild = false,
  variant = "default",
  className = "",
  ...props
}: ButtonProps) {
  const Component = asChild ? Slot : "button";
  return (
    <Component
      className={`ui-button ui-button-${variant} ${className}`.trim()}
      {...props}
    />
  );
}
