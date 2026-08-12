import "./globals.css";

import type { Metadata } from "next";

export const metadata: Metadata = {
  title: "NEXA — Create motion from an idea",
  description: "NEXA turns your ideas and reference images into video.",
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en">
      <head>
        <link rel="icon" href="/favicon.ico" />
      </head>
      <body>{children}</body>
    </html>
  );
}
