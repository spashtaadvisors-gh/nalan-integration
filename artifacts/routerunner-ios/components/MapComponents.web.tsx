import React from 'react';
import { View, type ViewProps } from 'react-native';

export type MapPressEvent = {
  nativeEvent: {
    coordinate: {
      latitude: number;
      longitude: number;
    };
  };
};

export default function MapView(props: ViewProps) {
  return <View {...props} />;
}

export function Marker() {
  return null;
}

export function Polyline() {
  return null;
}