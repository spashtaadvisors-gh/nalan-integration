import React, { useState } from 'react';
import { View, StyleSheet, FlatList, RefreshControl, TouchableOpacity } from 'react-native';
import { useRouter } from 'expo-router';
import { useColors } from '@/hooks/useColors';
import { Typography } from '@/components/Typography';
import { useListDeliveries, useGetMyProfile, Delivery } from '@workspace/api-client-react';
import { useSafeAreaInsets } from 'react-native-safe-area-context';
import { Feather } from '@expo/vector-icons';
import { Card } from '@/components/Card';
import { useAuth } from '@/components/AuthContext';

export default function DeliveriesScreen() {
  const colors = useColors();
  const insets = useSafeAreaInsets();
  const router = useRouter();
  const { logout } = useAuth();
  
  const { data: profile, error: profileError } = useGetMyProfile();
  
  if (profileError && (profileError as any)?.status === 401) {
    logout().then(() => {
      router.replace('/');
    });
  }

  const { data: deliveries, isLoading, refetch, isRefetching } = useListDeliveries();

  const renderDelivery = ({ item }: { item: Delivery }) => {
    const getStatusColor = () => {
      switch (item.status) {
        case 'pending': return colors.statusPending;
        case 'assigned': return colors.statusAssigned;
        case 'picked_up': return colors.statusPickedUp;
        case 'delivered': return colors.statusDelivered;
        default: return colors.mutedForeground;
      }
    };

    const getStatusText = () => {
      switch (item.status) {
        case 'pending': return 'Pending';
        case 'assigned': return 'Assigned';
        case 'picked_up': return 'Picked Up';
        case 'delivered': return 'Delivered';
        default: return item.status;
      }
    };

    return (
      <TouchableOpacity 
        activeOpacity={0.8}
        onPress={() => router.push(`/delivery/${item.id}`)}
        testID={`delivery-card-${item.id}`}
      >
        <Card style={styles.card}>
          <View style={styles.cardHeader}>
            <Typography variant="h4">${(item.price / 100).toFixed(2)}</Typography>
            <View style={[styles.statusBadge, { backgroundColor: getStatusColor() + '20' }]}>
              <View style={[styles.statusDot, { backgroundColor: getStatusColor() }]} />
              <Typography variant="caption" style={{ color: getStatusColor(), fontFamily: 'PlusJakartaSans_600SemiBold' }}>
                {getStatusText()}
              </Typography>
            </View>
          </View>
          
          <View style={styles.routeContainer}>
            <View style={styles.routeTimeline}>
              <View style={[styles.dot, { borderColor: colors.primary }]} />
              <View style={[styles.line, { backgroundColor: colors.border }]} />
              <View style={[styles.dot, { borderColor: colors.accent, backgroundColor: colors.accent }]} />
            </View>
            <View style={styles.routeAddresses}>
              <View style={styles.addressBlock}>
                <Typography variant="caption" color={colors.mutedForeground}>Pickup</Typography>
                <Typography variant="body" numberOfLines={1}>{item.pickupAddress}</Typography>
              </View>
              <View style={styles.addressBlock}>
                <Typography variant="caption" color={colors.mutedForeground}>Dropoff</Typography>
                <Typography variant="body" numberOfLines={1}>{item.dropoffAddress}</Typography>
              </View>
            </View>
          </View>

          <Typography variant="caption" color={colors.mutedForeground} numberOfLines={1} style={styles.description}>
            {item.description}
          </Typography>
        </Card>
      </TouchableOpacity>
    );
  };

  const renderEmpty = () => {
    if (isLoading) return null;
    return (
      <View style={styles.emptyContainer}>
        <Feather name="package" size={48} color={colors.mutedForeground} style={{ marginBottom: 16 }} />
        <Typography variant="h3" style={{ marginBottom: 8 }}>No deliveries found</Typography>
        <Typography variant="body" color={colors.mutedForeground} style={{ textAlign: 'center' }}>
          {profile?.role === 'customer' 
            ? "You haven't requested any deliveries yet."
            : "There are no available deliveries nearby right now."}
        </Typography>
      </View>
    );
  };

  return (
    <View style={[styles.container, { backgroundColor: colors.background }]}>
      <View style={[styles.header, { paddingTop: insets.top + 16, backgroundColor: colors.background, borderBottomColor: colors.border }]}>
        <Typography variant="h1">
          {profile?.role === 'customer' ? 'My Deliveries' : 'Available Jobs'}
        </Typography>
      </View>
      <FlatList
        data={deliveries || []}
        keyExtractor={(item) => item.id.toString()}
        renderItem={renderDelivery}
        contentContainerStyle={[styles.listContent, { paddingBottom: insets.bottom + 84 + 24 }]}
        ListEmptyComponent={renderEmpty}
        refreshControl={
          <RefreshControl
            refreshing={isRefetching}
            onRefresh={refetch}
            tintColor={colors.primary}
            colors={[colors.primary]}
          />
        }
      />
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
  listContent: {
    padding: 16,
    flexGrow: 1,
  },
  card: {
    marginBottom: 16,
    padding: 20,
  },
  cardHeader: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    marginBottom: 20,
  },
  statusBadge: {
    flexDirection: 'row',
    alignItems: 'center',
    paddingHorizontal: 10,
    paddingVertical: 4,
    borderRadius: 16,
  },
  statusDot: {
    width: 6,
    height: 6,
    borderRadius: 3,
    marginRight: 6,
  },
  routeContainer: {
    flexDirection: 'row',
    marginBottom: 16,
  },
  routeTimeline: {
    width: 20,
    alignItems: 'center',
    marginRight: 12,
  },
  dot: {
    width: 12,
    height: 12,
    borderRadius: 6,
    borderWidth: 2,
    backgroundColor: '#fff',
  },
  line: {
    width: 2,
    flex: 1,
    marginVertical: 4,
  },
  routeAddresses: {
    flex: 1,
  },
  addressBlock: {
    marginBottom: 16,
  },
  description: {
    marginTop: 4,
  },
  emptyContainer: {
    flex: 1,
    justifyContent: 'center',
    alignItems: 'center',
    padding: 32,
    minHeight: 400,
  },
});
