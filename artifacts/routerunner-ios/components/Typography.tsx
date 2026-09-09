import React from 'react';
import {
  Text,
  TextProps,
  StyleSheet,
  StyleProp,
  TextStyle,
} from 'react-native';
import { useColors } from '@/hooks/useColors';

interface TypographyProps extends TextProps {
  variant?: 'h1' | 'h2' | 'h3' | 'h4' | 'body' | 'label' | 'caption';
  color?: string;
  weight?: 'regular' | 'medium' | 'semibold' | 'bold';
}

export function Typography({
  variant = 'body',
  color,
  weight,
  style,
  children,
  ...props
}: TypographyProps) {
  const colors = useColors();

  const getFontFamily = () => {
    const isDisplay = ['h1', 'h2', 'h3', 'h4'].includes(variant);
    
    if (isDisplay) {
      switch (weight) {
        case 'regular': return 'Outfit_400Regular';
        case 'medium': return 'Outfit_500Medium';
        case 'semibold': return 'Outfit_600SemiBold';
        case 'bold': return 'Outfit_700Bold';
        default: return 'Outfit_700Bold';
      }
    } else {
      switch (weight) {
        case 'regular': return 'PlusJakartaSans_400Regular';
        case 'medium': return 'PlusJakartaSans_500Medium';
        case 'semibold': return 'PlusJakartaSans_600SemiBold';
        case 'bold': return 'PlusJakartaSans_700Bold';
        default: return 'PlusJakartaSans_400Regular';
      }
    }
  };

  const getVariantStyles = (): StyleProp<TextStyle> => {
    switch (variant) {
      case 'h1': return { fontSize: 32, lineHeight: 40 };
      case 'h2': return { fontSize: 24, lineHeight: 32 };
      case 'h3': return { fontSize: 20, lineHeight: 28 };
      case 'h4': return { fontSize: 18, lineHeight: 24 };
      case 'body': return { fontSize: 16, lineHeight: 24 };
      case 'label': return { fontSize: 14, lineHeight: 20, fontFamily: 'PlusJakartaSans_500Medium' };
      case 'caption': return { fontSize: 12, lineHeight: 16, color: colors.mutedForeground };
    }
  };

  return (
    <Text
      style={[
        {
          fontFamily: getFontFamily(),
          color: color || colors.foreground,
        },
        getVariantStyles(),
        style,
      ]}
      {...props}
    >
      {children}
    </Text>
  );
}
