import React, { useState, useEffect } from 'react';
import { View, StyleSheet, Alert, Platform, Linking, TouchableOpacity } from 'react-native';
import { useRouter } from 'expo-router';
import { useColors } from '@/hooks/useColors';
import { Typography } from '@/components/Typography';
import { Input } from '@/components/Input';
import { Button } from '@/components/Button';
import { useCreateDelivery, useGetMyProfile } from '@workspace/api-client-react';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { KeyboardAwareScrollViewCompat } from '@/components/KeyboardAwareScrollViewCompat';
import * as Location from 'expo-location';
import MapView, { Marker, type MapPressEvent } from '@/components/MapComponents';

type EndpointType = 'pickup' | 'dropoff';

export default function CreateDeliveryScreen() {
  const colors = useColors();
  const router = useRouter();
  const insets = useSafeAreaInsets();
  const createDelivery = useCreateDelivery();
  const { data: profile } = useGetMyProfile();

  const [pickupAddress, setPickupAddress] = useState('');
  const [dropoffAddress, setDropoffAddress] = useState('');
  const [description, setDescription] = useState('');
  const [price, setPrice] = useState('');

  const [pickupCoords, setPickupCoords] = useState<{ lat: string; lng: string }>({ lat: '', lng: '' });
  const [dropoffCoords, setDropoffCoords] = useState<{ lat: string; lng: string }>({ lat: '', lng: '' });
  
  const [activeEndpoint, setActiveEndpoint] = useState<EndpointType>('pickup');

  const [locationPermission, requestPermission] = Location.useForegroundPermissions();
  const [initialRegion, setInitialRegion] = useState<{ latitude: number; longitude: number } | null>(null);

  useEffect(() => {
    if (locationPermission?.granted) {
      Location.getCurrentPositionAsync({}).then((loc) => {
        setInitialRegion(loc.coords);
        // Default pickup to current location
        setPickupCoords({ 
          lat: loc.coords.latitude.toString(), 
          lng: loc.coords.longitude.toString() 
        });
        setActiveEndpoint('dropoff'); // move focus to dropoff
      });
    }
  }, [locationPermission]);

  if (profile?.role !== 'customer') {
    return (
      <View style={[styles.container, { backgroundColor: colors.background, justifyContent: 'center', alignItems: 'center', padding: 24 }]}>
        <Typography variant="h3" style={{ marginBottom: 8 }}>Customers Only</Typography>
        <Typography variant="body" color={colors.mutedForeground} style={{ textAlign: 'center', marginBottom: 24 }}>
          Only customers can create new deliveries. Drivers can claim available deliveries from the Deliveries tab.
        </Typography>
        <Button title="Go to Deliveries" onPress={() => router.replace('/(tabs)/deliveries')} />
      </View>
    );
  }

  const validateCoords = (latStr: string, lngStr: string) => {
    const lat = parseFloat(latStr);
    const lng = parseFloat(lngStr);
    if (isNaN(lat) || isNaN(lng)) return false;
    if (lat < -90 || lat > 90) return false;
    if (lng < -180 || lng > 180) return false;
    return true;
  };

  const handleCreate = () => {
    if (!pickupAddress || !dropoffAddress || !description || !price) {
      Alert.alert('Error', 'Please fill in all text fields');
      return;
    }

    if (!validateCoords(pickupCoords.lat, pickupCoords.lng)) {
      Alert.alert('Error', 'Please provide valid pickup coordinates');
      return;
    }

    if (!validateCoords(dropoffCoords.lat, dropoffCoords.lng)) {
      Alert.alert('Error', 'Please provide valid dropoff coordinates');
      return;
    }

    const priceCents = Math.round((parseFloat(price) || 0) * 100);
    if (priceCents <= 0) {
      Alert.alert('Error', 'Please provide a valid price');
      return;
    }

    createDelivery.mutate(
      {
        data: {
          pickupAddress,
          pickupLat: parseFloat(pickupCoords.lat),
          pickupLng: parseFloat(pickupCoords.lng),
          dropoffAddress,
          dropoffLat: parseFloat(dropoffCoords.lat),
          dropoffLng: parseFloat(dropoffCoords.lng),
          description,
          price: priceCents,
        }
      },
      {
        onSuccess: () => {
          Alert.alert('Success', 'Delivery created successfully', [
            { text: 'OK', onPress: () => router.push('/(tabs)/deliveries') }
          ]);
        },
        onError: () => {
          Alert.alert('Error', 'Failed to create delivery');
        }
      }
    );
  };

  const handlePermissionRequest = async () => {
    if (locationPermission && !locationPermission.canAskAgain) {
      if (Platform.OS !== 'web') {
        try {
          await Linking.openSettings();
        } catch (e) {
          console.error(e);
        }
      }
    } else {
      requestPermission();
    }
  };

  const handleMapPress = (e: MapPressEvent) => {
    const { latitude, longitude } = e.nativeEvent.coordinate;
    if (activeEndpoint === 'pickup') {
      setPickupCoords({ lat: latitude.toString(), lng: longitude.toString() });
    } else {
      setDropoffCoords({ lat: latitude.toString(), lng: longitude.toString() });
    }
  };

  const pLat = parseFloat(pickupCoords.lat);
  const pLng = parseFloat(pickupCoords.lng);
  const dLat = parseFloat(dropoffCoords.lat);
  const dLng = parseFloat(dropoffCoords.lng);

  const hasPickupMarker = !isNaN(pLat) && !isNaN(pLng);
  const hasDropoffMarker = !isNaN(dLat) && !isNaN(dLng);

  const renderMap = () => {
    if (Platform.OS === 'web') {
      return (
        <View style={[styles.mapPlaceholder, { backgroundColor: colors.muted }]}>
          <Typography variant="body" color={colors.mutedForeground}>Map preview not available on web</Typography>
        </View>
      );
    }
    
    if (!locationPermission?.granted) {
      return (
        <View style={[styles.mapPlaceholder, { backgroundColor: colors.card, borderColor: colors.border, borderWidth: 1 }]}>
          <Typography variant="body" style={{ marginBottom: 16 }}>Location access makes setting pickup easier</Typography>
          <Button 
            title={locationPermission && !locationPermission.canAskAgain ? "Open Settings" : "Enable Location"} 
            onPress={handlePermissionRequest} 
            variant="outline" 
            size="sm" 
            testID="btn-enable-location"
          />
        </View>
      );
    }

    return (
      <View style={[styles.mapContainer, { borderColor: colors.border }]}>
        <View style={styles.endpointToggle}>
          <TouchableOpacity 
            style={[styles.toggleButton, activeEndpoint === 'pickup' && { backgroundColor: colors.primary }]}
            onPress={() => setActiveEndpoint('pickup')}
            testID="btn-toggle-pickup"
          >
            <Typography variant="caption" color={activeEndpoint === 'pickup' ? colors.primaryForeground : colors.foreground}>
              Set Pickup
            </Typography>
          </TouchableOpacity>
          <TouchableOpacity 
            style={[styles.toggleButton, activeEndpoint === 'dropoff' && { backgroundColor: colors.primary }]}
            onPress={() => setActiveEndpoint('dropoff')}
            testID="btn-toggle-dropoff"
          >
            <Typography variant="caption" color={activeEndpoint === 'dropoff' ? colors.primaryForeground : colors.foreground}>
              Set Dropoff
            </Typography>
          </TouchableOpacity>
        </View>
        <MapView
          style={styles.map}
          initialRegion={initialRegion ? {
            latitude: initialRegion.latitude,
            longitude: initialRegion.longitude,
            latitudeDelta: 0.0922,
            longitudeDelta: 0.0421,
          } : undefined}
          showsUserLocation
          onPress={handleMapPress}
          testID="map-view"
        >
          {hasPickupMarker && (
            <Marker coordinate={{ latitude: pLat, longitude: pLng }} title="Pickup" pinColor={colors.primary} />
          )}
          {hasDropoffMarker && (
            <Marker coordinate={{ latitude: dLat, longitude: dLng }} title="Dropoff" pinColor={colors.accent} />
          )}
        </MapView>
      </View>
    );
  };

  return (
    <View style={[styles.container, { backgroundColor: colors.background }]}>
      <View style={[styles.header, { paddingTop: insets.top + 16, backgroundColor: colors.background, borderBottomColor: colors.border }]}>
        <Typography variant="h1">New Delivery</Typography>
      </View>
      
      <KeyboardAwareScrollViewCompat
        contentContainerStyle={[
          styles.scrollContent,
          { paddingBottom: insets.bottom + 84 + 24 }
        ]}
      >
        <Typography variant="body" color={colors.mutedForeground} style={{ marginBottom: 16 }}>
          {Platform.OS !== 'web' ? 'Tap the map to set locations, or enter coordinates manually.' : 'Enter addresses and coordinates below.'}
        </Typography>

        {renderMap()}

        <View style={[styles.form, { backgroundColor: colors.card, borderColor: colors.border }]}>
          <Input
            label="Pickup Address"
            placeholder="123 Main St"
            value={pickupAddress}
            onChangeText={setPickupAddress}
            testID="input-pickup-address"
          />
          
          <View style={styles.row}>
            <Input
              label="Pickup Lat"
              placeholder="37.77"
              value={pickupCoords.lat}
              onChangeText={(val) => setPickupCoords(prev => ({ ...prev, lat: val }))}
              containerStyle={styles.halfInput}
              keyboardType="numbers-and-punctuation"
              testID="input-pickup-lat"
            />
            <Input
              label="Pickup Lng"
              placeholder="-122.41"
              value={pickupCoords.lng}
              onChangeText={(val) => setPickupCoords(prev => ({ ...prev, lng: val }))}
              containerStyle={styles.halfInput}
              keyboardType="numbers-and-punctuation"
              testID="input-pickup-lng"
            />
          </View>

          <Input
            label="Dropoff Address"
            placeholder="456 Market St"
            value={dropoffAddress}
            onChangeText={setDropoffAddress}
            testID="input-dropoff-address"
          />

          <View style={styles.row}>
            <Input
              label="Dropoff Lat"
              placeholder="37.78"
              value={dropoffCoords.lat}
              onChangeText={(val) => setDropoffCoords(prev => ({ ...prev, lat: val }))}
              containerStyle={styles.halfInput}
              keyboardType="numbers-and-punctuation"
              testID="input-dropoff-lat"
            />
            <Input
              label="Dropoff Lng"
              placeholder="-122.40"
              value={dropoffCoords.lng}
              onChangeText={(val) => setDropoffCoords(prev => ({ ...prev, lng: val }))}
              containerStyle={styles.halfInput}
              keyboardType="numbers-and-punctuation"
              testID="input-dropoff-lng"
            />
          </View>

          <Input
            label="What are you sending?"
            placeholder="Small box, documents..."
            value={description}
            onChangeText={setDescription}
            testID="input-description"
          />
          <Input
            label="Offered Price ($)"
            placeholder="15.00"
            value={price}
            onChangeText={setPrice}
            keyboardType="decimal-pad"
            testID="input-price"
          />
          
          <Button
            title="Create Request"
            onPress={handleCreate}
            isLoading={createDelivery.isPending}
            style={{ marginTop: 8 }}
            testID="btn-create-delivery"
          />
        </View>
      </KeyboardAwareScrollViewCompat>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
  },
  header: {
    paddingHorizontal: 24,
    paddingBottom: 16,
    borderBottomWidth: 1,
  },
  scrollContent: {
    padding: 24,
  },
  mapContainer: {
    height: 240,
    borderRadius: 20,
    overflow: 'hidden',
    marginBottom: 24,
    borderWidth: 1,
  },
  map: {
    flex: 1,
  },
  endpointToggle: {
    position: 'absolute',
    top: 12,
    left: 12,
    right: 12,
    zIndex: 10,
    flexDirection: 'row',
    backgroundColor: 'rgba(255, 255, 255, 0.9)',
    borderRadius: 12,
    padding: 4,
    shadowColor: '#000',
    shadowOffset: { width: 0, height: 2 },
    shadowOpacity: 0.1,
    shadowRadius: 4,
    elevation: 3,
  },
  toggleButton: {
    flex: 1,
    paddingVertical: 8,
    alignItems: 'center',
    borderRadius: 8,
  },
  mapPlaceholder: {
    height: 200,
    borderRadius: 20,
    marginBottom: 24,
    justifyContent: 'center',
    alignItems: 'center',
    padding: 20,
  },
  form: {
    padding: 24,
    borderRadius: 24,
    borderWidth: 1,
  },
  row: {
    flexDirection: 'row',
    gap: 12,
  },
  halfInput: {
    flex: 1,
  }
});
