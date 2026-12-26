import {Text} from '@/components/layout/typography';
import Image from 'next/image';
import {cn} from 'cn';

export interface ApellesLogoProps {
  variant?: 'mark' | 'lockup';
  tone?: 'ink' | 'inverse';
  markSize?: number;
  className?: string;
}

export function ApellesLogo({
  variant = 'mark',
  tone = 'ink',
  markSize = 28,
  className,
}: ApellesLogoProps) {
  return (
    <Text
      className={cn('inline-flex items-center gap-2 select-none', className)}
    >
      <Image
        src="/social/apelles.svg"
        alt=""
        width={markSize}
        height={markSize}
        unoptimized
        className={cn('shrink-0', tone === 'inverse' && 'brightness-0 invert')}
      />
      {variant === 'lockup' ? (
        <Text
          className={cn(
            'text-base/6 font-medium',
            tone === 'inverse' ? 'text-white' : 'text-foreground',
          )}
        >
          Apelles
        </Text>
      ) : null}
    </Text>
  );
}
