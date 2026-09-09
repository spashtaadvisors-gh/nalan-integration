import React, { useRef } from 'react';
import { View, StyleSheet, ScrollView, Alert, Platform } from 'react-native';
import { useLocalSearchParams, useRouter } from 'expo-router';
import { useColors } from '@/hooks/useColors';
import { Typography } from '@/components/Typography';
import { Button } from '@/components/Button';
import { Card } from '@/components/Card';
import { 
  useGetDelivery, 
  useUpdateDelivery, 
  useDeleteDelivery, 
  useClaimDelivery,
  useGetMyProfile,
  getGetDeliveryQueryKey,
  getListDeliveriesQueryKey
} from '@workspace/api-client-react';
import { useQueryClient } from '@tanstack/react-query';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { Feather } from '@expo/vector-icons';
import MapView, { Marker, Polyline } from '@/components/MapComponents';

export default function DeliveryDetailScreen() {
  const { id } = useLocalSearchParams<{ id: string }>();
  const deliveryId = parseInt(id, 10);
  
  const colors = useColors();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const queryClient = useQueryClient();

  const { data: profile } = useGetMyProfile();
  const { data: delivery, isLoading } = useGetDelivery(deliveryId);
  
  const updateDelivery = useUpdateDelivery();
  const deleteDelivery = useDeleteDelivery();
  const claimDelivery = useClaimDelivery();

  const handleCancel = () => {
    Alert.alert(
      'Cancel Delivery',
      'Are you sure you want to cancel this delivery request?',
      [
        { text: 'No', style: 'cancel' },
        { 
          text: 'Yes, Cancel', 
          style: 'destructive',
          onPress: () => {
            deleteDelivery.mutate(
              { id: deliveryId },
              {
                onSuccess: () => {
                  queryClient.invalidateQueries({ queryKey: getListDeliveriesQueryKey() });
                  router.back();
                },
                onError: () => Alert.alert('Error', 'Failed to cancel delivery')
              }
            );
          }
        }
      ]
    );
  };

  const handleClaim = () => {
    claimDelivery.mutate(
      { id: deliveryId },
      {
        onSuccess: (data) => {
          queryClient.setQueryData(getGetDeliveryQueryKey(deliveryId), data);
          queryClient.invalidateQueries({ queryKey: getListDeliveriesQueryKey() });
          Alert.alert('Success', 'You have claimed this delivery!');
        },
        onError: (err: any) => {
          if (err?.status === 409) {
            Alert.alert('Conflict', 'This delivery has already been claimed by another driver.');
          } else {
            Alert.alert('Error', 'Failed to claim delivery');
          }
        }
      }
    );
  };

  const handleUpdateStatus = (newStatus: 'picked_up' | 'delivered') => {
    updateDelivery.mutate(
      { id: deliveryId, data: { status: newStatus } },
      {
        onSuccess: (data) => {
          queryClient.setQueryData(getGetDeliveryQueryKey(deliveryId), data);
          queryClient.invalidateQueries({ queryKey: getListDeliveriesQueryKey() });
        },
        onError: () => Alert.alert('Error', 'Failed to update status')
      }
    );
  };

  if (isLoading || !delivery) {
    return (
      <View style={[styles.container, { backgroundColor: colors.background }]} />
    );
  }

  const isCustomer = profile?.role === 'customer' && delivery.customerId === profile?.userId;
  const isAssignedDriver = profile?.role === 'driver' && delivery.driverId === profile?.userId;
  const isAvailableToClaim = profile?.role === 'driver' && delivery.status === 'pending';

  const getStatusColor = () => {
    switch (delivery.status) {
      case 'pending': return colors.statusPending;
      case 'assigned': return colors.statusAssigned;
      case 'picked_up': return colors.statusPickedUp;
      case 'delivered': return colors.statusDelivered;
      default: return colors.mutedForeground;
    }
  };

  const renderMap = () => {
    if (Platform.OS === 'web') return null;

    return (
      <View style={[styles.mapContainer, { borderColor: colors.border }]}>
        <MapView
          style={styles.map}
          initialRegion={{
            latitude: (delivery.pickupLat + delivery.dropoffLat) / 2,
            longitude: (delivery.pickupLng + delivery.dropoffLng) / 2,
            latitudeDelta: Math.abs(delivery.pickupLat - delivery.dropoffLat) * 2 + 0.02,
            longitudeDelta: Math.abs(delivery.pickupLng - delivery.dropoffLng) * 2 + 0.02,
          }}
          testID="map-delivery-detail"
        >
          <Marker 
            coordinate={{ latitude: delivery.pickupLat, longitude: delivery.pickupLng }}
            title="Pickup"
            pinColor={colors.primary}
            testID="marker-pickup"
          />
          <Marker 
            coordinate={{ latitude: delivery.dropoffLat, longitude: delivery.dropoffLng }}
            title="Dropoff"
            pinColor={colors.accent}
            testID="marker-dropoff"
          />
          <Polyline
            coordinates={[
              { latitude: delivery.pickupLat, longitude: delivery.pickupLng },
              { latitude: delivery.dropoffLat, longitude: delivery.dropoffLng }
            ]}
            strokeColor={colors.primary}
            strokeWidth={3}
            lineDashPattern={[5, 5]}
          />
        </MapView>
      </View>
    );
  };

  return (
    <View style={[styles.container, { backgroundColor: colors.background }]}>
      <View style={[styles.header, { paddingTop: insets.top, backgroundColor: colors.card, borderBottomColor: colors.border }]}>
        <Button 
          title="" 
          icon={<Feather name="arrow-left" size={24} color={colors.foreground} />} 
          variant="ghost" 
          onPress={() => router.back()} 
          style={styles.backButton}
          testID="btn-back"
        />
        <Typography variant="h3">Delivery Details</Typography>
        <View style={{ width: 48 }} />
      </View>
      
      <ScrollView contentContainerStyle={[styles.scrollContent, { paddingBottom: insets.bottom + 24 }]}>
        {renderMap()}

        <Card style={styles.card}>
          <View style={styles.cardHeader}>
            <Typography variant="h2">${(delivery.price / 100).toFixed(2)}</Typography>
            <View style={[styles.statusBadge, { backgroundColor: getStatusColor() + '20' }]}>
              <Typography variant="label" style={{ color: getStatusColor() }}>
                {delivery.status.replace('_', ' ').toUpperCase()}
              </Typography>
            </View>
          </View>

          <Typography variant="body" style={styles.description}>{delivery.description}</Typography>
          
          <View style={[styles.divider, { backgroundColor: colors.border }]} />

          <View style={styles.addressBlock}>
            <View style={styles.iconWrapper}>
              <Feather name="package" size={16} color={colors.primary} />
            </View>
            <View style={{ flex: 1 }}>
              <Typography variant="caption" color={colors.mutedForeground}>Pickup Address</Typography>
              <Typography variant="body">{delivery.pickupAddress}</Typography>
            </View>
          </View>

          <View style={styles.addressBlock}>
            <View style={styles.iconWrapper}>
              <Feather name="map-pin" size={16} color={colors.accent} />
            </View>
            <View style={{ flex: 1 }}>
              <Typography variant="caption" color={colors.mutedForeground}>Dropoff Address</Typography>
              <Typography variant="body">{delivery.dropoffAddress}</Typography>
            </View>
          </View>
        </Card>

        <View style={styles.actionContainer}>
          {isCustomer && delivery.status === 'pending' && (
            <Button
              title="Cancel Delivery"
              variant="destructive"
              onPress={handleCancel}
              isLoading={deleteDelivery.isPending}
              testID="btn-cancel-delivery"
            />
          )}

          {isAvailableToClaim && (
            <Button
              title="Claim Delivery"
              onPress={handleClaim}
              isLoading={claimDelivery.isPending}
              testID="btn-claim-delivery"
            />
          )}

          {isAssignedDriver && delivery.status === 'assigned' && (
            <Button
              title="Mark as Picked Up"
              onPress={() => handleUpdateStatus('picked_up')}
              isLoading={updateDelivery.isPending}
              testID="btn-mark-picked-up"
            />
          )}

          {isAssignedDriver && delivery.status === 'picked_up' && (
            <Button
              title="Mark as Delivered"
              onPress={() => handleUpdateStatus('delivered')}
              isLoading={updateDelivery.isPending}
              style={{ backgroundColor: colors.statusDelivered }}
              testID="btn-mark-delivered"
            />
          )}
        </View>
      </ScrollView>
    </View>
  );
}

const styles = StyleSheet.create({
  container: {
    flex: 1,
  },
  header: {
    flexDirection: 'row',
    alignItems: 'center',
    justifyContent: 'space-between',
    paddingHorizontal: 8,
    paddingBottom: 16,
    borderBottomWidth: 1,
  },
  backButton: {
    width: 48,
    paddingHorizontal: 0,
  },
  scrollContent: {
    padding: 16,
  },
  mapContainer: {
    height: 240,
    borderRadius: 20,
    overflow: 'hidden',
    marginBottom: 16,
    borderWidth: 1,
  },
  map: {
    flex: 1,
  },
  card: {
    padding: 24,
    marginBottom: 24,
  },
  cardHeader: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    marginBottom: 16,
  },
  statusBadge: {
    paddingHorizontal: 12,
    paddingVertical: 6,
    borderRadius: 12,
  },
  description: {
    marginBottom: 16,
  },
  divider: {
    height: 1,
    marginVertical: 16,
  },
  addressBlock: {
    flexDirection: 'row',
    alignItems: 'flex-start',
    marginBottom: 16,
  },
  iconWrapper: {
    width: 24,
    marginTop: 2,
    marginRight: 12,
    alignItems: 'center',
  },
  actionContainer: {
    gap: 12,
  },
});
