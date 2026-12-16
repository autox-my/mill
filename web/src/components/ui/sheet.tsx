import * as React from "react";
import * as DialogPrimitive from "@radix-ui/react-dialog";
import { cn } from "@/lib/utils";

export const Sheet = DialogPrimitive.Root;
export const SheetTrigger = DialogPrimitive.Trigger;
export const SheetClose = DialogPrimitive.Close;
export const SheetTitle = DialogPrimitive.Title;
export const SheetDescription = DialogPrimitive.Description;

export const SheetContent = React.forwardRef<
  React.ComponentRef<typeof DialogPrimitive.Content>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Content>
>(({ className, children, ...props }, ref) => (
  <DialogPrimitive.Portal>
    <DialogPrimitive.Overlay className="mill-sheet-overlay fixed inset-0 z-40 bg-[var(--overlay-bg)] backdrop-blur-[2px]" />
    <DialogPrimitive.Content
      ref={ref}
      {...props}
      className={cn(
        "mill-sheet-content fixed top-1/2 left-1/2 z-50 flex max-h-[88dvh] w-[min(740px,calc(100vw-32px))] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-[8px] border border-[var(--border-strong)] bg-[var(--surface)] text-[var(--ink)] shadow-[var(--sheet-shadow)] focus:outline-none",
        className
      )}
    >
      {children}
    </DialogPrimitive.Content>
  </DialogPrimitive.Portal>
));
SheetContent.displayName = "SheetContent";
