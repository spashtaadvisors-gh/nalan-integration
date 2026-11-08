import React, { useEffect, useState } from 'react';
import { AppState, StyleSheet, Text, View } from 'react-native';
import { useQueryClient } from '@tanstack/react-query';
import { setBaseUrl, useGetDriverAvailability, useSetDriverAvailability } from '@workspace/api-client-react';
import { getGatewayUrl } from '@/services/gateway';
import { Card, Callout, PrimaryButton, SecondaryButton } from '@/components/ui';
import colors from '@/constants/colors';

export function DriverAvailability({ token, userId, connectionState }: {
  token: string; userId: string; connectionState: string;
}) {
  setBaseUrl(getGatewayUrl());
  const client = useQueryClient();
  const [error, setError] = useState('');
  const queryKey = ['driver-availability', getGatewayUrl(), userId, token];
  const request = { credentials: 'omit' as const, headers: { Authorization: `Bearer ${token}` } };
  const availability = useGetDriverAvailability({
    request,
    query: { queryKey, refetchInterval: 15000, staleTime: 0, retry: false },
  });
  const mutation = useSetDriverAvailability({ request });
  const { refetch } = availability;
  useEffect(() => { void refetch(); }, [connectionState, refetch]);
  useEffect(() => {
    const listener = AppState.addEventListener('change', (state) => {
      if (state === 'active') void refetch();
    });
    return () => listener.remove();
  }, [refetch]);

  const update = async () => {
    if (!availability.data || mutation.isPending) return;
    setError('');
    await client.cancelQueries({ queryKey });
    try {
      const result = await mutation.mutateAsync({ data: { isAvailable: !availability.data.isAvailable } });
      client.setQueryData(queryKey, result);
    } catch (value) {
      setError(value instanceof Error ? value.message : 'Could not save availability.');
    } finally {
      await client.invalidateQueries({ queryKey });
    }
  };
  const state = availability.data;
  return (
    <Card style={styles.card}>
      <View testID="driver-availability">
        <Text style={styles.title}>{availability.isError ? 'Availability could not be confirmed' :
          !state ? 'Loading availability…' : state.isAvailable ? 'Available for offers' : 'Unavailable for new offers'}</Text>
        <Text style={styles.copy}>Your choice is saved by dispatch. Going unavailable does not cancel offers already received or active deliveries.</Text>
        {state && !state.isActive ? <Text style={styles.copy}>Dispatch must activate your driver account before you can go available.</Text> : null}
        {state ? <PrimaryButton
          title={state.isAvailable ? 'Go unavailable' : 'Go available'}
          loading={mutation.isPending}
          disabled={availability.isError || (!state.isActive && !state.isAvailable)}
          onPress={() => void update()}
        /> : null}
        {availability.isError || error ? (
          <Callout tone="error"><Text style={styles.copy}>{error || 'Could not load availability. Check your connection and retry.'}</Text>
            <SecondaryButton title="Retry availability" onPress={() => { setError(''); void refetch(); }} />
          </Callout>
        ) : null}
        <Text style={styles.copy}>Available drivers also need a recent shared location and a live connection to receive nearby offers.</Text>
      </View>
    </Card>
  );
}

const styles = StyleSheet.create({
  card: { marginTop: 14 },
  title: { fontFamily: 'Inter_600SemiBold', fontSize: 15, color: colors.light.foreground },
  copy: { fontFamily: 'Inter_400Regular', fontSize: 12, lineHeight: 18, color: colors.light.mutedForeground, marginVertical: 8 },
});
