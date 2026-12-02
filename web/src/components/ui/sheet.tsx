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
    <DialogPrimitive.Overlay className="mill-sheet-overlay fixed inset-0 z-40 bg-black/45" />
    <DialogPrimitive.Content
      ref={ref}
      {...props}
      className={cn(
        "mill-sheet-content fixed inset-y-0 right-0 z-50 h-dvh w-[min(580px,100vw)] overflow-y-auto border-l border-[var(--border)] bg-[var(--surface)] text-[var(--ink)] shadow-xl focus:outline-none",
        className
      )}
    >
      {children}
    </DialogPrimitive.Content>
  </DialogPrimitive.Portal>
));
SheetContent.displayName = "SheetContent";
