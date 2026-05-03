import { MapContainer, TileLayer, Marker, useMapEvents, useMap } from "react-leaflet";
import { useEffect } from "react";
import L from "leaflet";
import markerIcon from "leaflet/dist/images/marker-icon.png";
import markerIcon2x from "leaflet/dist/images/marker-icon-2x.png";
import markerShadow from "leaflet/dist/images/marker-shadow.png";

delete (L.Icon.Default.prototype as any)._getIconUrl;
L.Icon.Default.mergeOptions({
  iconUrl: markerIcon,
  iconRetinaUrl: markerIcon2x,
  shadowUrl: markerShadow,
});

function MapRecenter({ position }: { position: [number, number] }) {
  const map = useMap();
  useEffect(() => {
    map.setView(position, map.getZoom());
  }, [position, map]);
  return null;
}

function LocationMarker({
  position,
  setPosition,
}: {
  position: [number, number] | null;
  setPosition: (pos: [number, number]) => void;
}) {
  useMapEvents({
    click(e) {
      setPosition([e.latlng.lat, e.latlng.lng]);
    },
  });
  return position === null ? null : <Marker position={position} />;
}

interface MapPickerProps {
  value: [number, number] | null;
  onChange: (pos: [number, number]) => void;
}

export function MapPicker({ value, onChange }: MapPickerProps) {
  const center: [number, number] = value ?? [40.7128, -74.006];

  return (
    <div className="h-[180px] w-full rounded-md border overflow-hidden relative z-0">
      <MapContainer
        center={center}
        zoom={14}
        scrollWheelZoom={false}
        style={{ height: "100%", width: "100%" }}
      >
        <TileLayer
          attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
          url="https://{s}.basemaps.cartocdn.com/light_all/{z}/{x}/{y}{r}.png"
        />
        {value && <MapRecenter position={value} />}
        <LocationMarker position={value} setPosition={onChange} />
      </MapContainer>
      <div className="absolute bottom-1 right-1 z-[1000] bg-background/80 backdrop-blur text-xs px-1.5 py-0.5 rounded text-muted-foreground pointer-events-none">
        Click to reposition pin
      </div>
    </div>
  );
}
