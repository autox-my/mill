import { useEffect, useState } from "react";
import { useReducedMotion, useSpring } from "motion/react";

interface NumberTickerProps {
  value: number;
  format?: (n: number) => string;
  className?: string;
}

export function NumberTicker({ value, format, className }: NumberTickerProps) {
  const reduced = useReducedMotion();
  const spring = useSpring(value, { stiffness: 180, damping: 28, mass: 0.6 });
  const [display, setDisplay] = useState(value);

  useEffect(() => {
    if (reduced) {
      setDisplay(value);
      return;
    }
    spring.set(value);
  }, [value, reduced, spring]);

  useEffect(() => {
    if (reduced) return;
    return spring.on("change", (latest) => {
      setDisplay(latest);
    });
  }, [reduced, spring]);

  const rendered = format ? format(display) : String(Math.round(display));
  return <span className={className}>{rendered}</span>;
}
