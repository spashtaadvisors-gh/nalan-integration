/**
 * Semantic design tokens for the mobile app.
 *
 * These tokens mirror the naming conventions used in web artifacts (index.css)
 * so that multi-artifact projects share a cohesive visual identity.
 *
 * Replace the placeholder values below with values that match the project's
 * brand. If a sibling web artifact exists, read its index.css and convert the
 * HSL values to hex so both artifacts use the same palette.
 *
 * To add dark mode, add a `dark` key with the same token names.
 * The useColors() hook will automatically pick it up.
 */

const colors = {
  light: {
    text: '#182A3A',
    tint: '#E58A32',
    background: '#F6F4EF',
    foreground: '#182A3A',
    card: '#FFFFFF',
    cardForeground: '#182A3A',
    primary: '#E58A32',
    primaryForeground: '#182A3A',
    secondary: '#E9EEF0',
    secondaryForeground: '#263A4A',
    muted: '#ECE9E2',
    mutedForeground: '#71808B',
    accent: '#F8E9D8',
    accentForeground: '#754716',
    destructive: '#B84E45',
    destructiveForeground: '#FFFFFF',
    border: '#E4E0D7',
    input: '#D9D6CD',
    success: '#287454',
    navy: '#10263B',
  },

  radius: 16,
};

export default colors;
