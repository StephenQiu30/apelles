import type {Metadata} from 'next';
import type {ReactNode} from 'react';
import {Geist, Geist_Mono} from 'next/font/google';
import {BasicLayout} from '@/components/layout/basic_layout';
import {Toaster} from '@/components/ui/sonner';
import {TooltipProvider} from '@/components/ui/tooltip';
import {getServerSession} from '@/lib/auth/session';
import {brandFullTitle, projectDescription} from '@/lib/project';
import './globals.css';

const geistSans = Geist({
  variable: '--font-geist-sans',
  subsets: ['latin'],
});

const geistMono = Geist_Mono({
  variable: '--font-geist-mono',
  subsets: ['latin'],
});

export const metadata: Metadata = {
  title: {
    default: `${brandFullTitle} · 社区`,
    template: `%s · ${brandFullTitle}`,
  },
  description: projectDescription,
  icons: {icon: '/social/apelles.svg'},
};

export default async function RootLayout({
  children,
}: Readonly<{
  children: ReactNode;
}>) {
  const user = await getServerSession();

  return (
    <html
      lang="zh-CN"
      className={`${geistSans.variable} ${geistMono.variable}`}
    >
      <body className="min-h-screen bg-background font-sans text-foreground antialiased">
        <TooltipProvider>
          <BasicLayout user={user}>{children}</BasicLayout>
          <Toaster position="top-center" />
        </TooltipProvider>
      </body>
    </html>
  );
}
