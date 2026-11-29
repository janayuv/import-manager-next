import * as React from 'react';
import { cn } from '@/lib/utils';

export const ICON_STROKE_WIDTH = 1.75;

const SIZE_CLASSES = {
  xs: 'h-3.5 w-3.5',
  sm: 'h-4 w-4',
  md: 'h-5 w-5',
  lg: 'h-6 w-6',
} as const;

export type AppIconSize = keyof typeof SIZE_CLASSES;

export interface AppIconProps {
  icon: React.ComponentType<{ className?: string; strokeWidth?: number }>;
  size?: AppIconSize;
  strokeWidth?: number;
  className?: string;
}

export function AppIcon({
  icon: Icon,
  size = 'sm',
  strokeWidth = ICON_STROKE_WIDTH,
  className,
}: AppIconProps) {
  return (
    <Icon
      strokeWidth={strokeWidth}
      className={cn('shrink-0', SIZE_CLASSES[size], className)}
      aria-hidden="true"
    />
  );
}
