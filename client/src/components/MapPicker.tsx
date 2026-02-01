import { MapContainer, TileLayer, Marker, useMapEvents } from "react-leaflet";
import { useState, useEffect } from "react";
import L from "leaflet";
import markerIcon from "leaflet/dist/images/marker-icon.png";
import markerIcon2x from "leaflet/dist/images/marker-icon-2x.png";
import markerShadow from "leaflet/dist/images/marker-shadow.png";

// Fix for leaflet marker icons
delete (L.Icon.Default.prototype as any)._getIconUrl;
L.Icon.Default.mergeOptions({
  iconUrl: markerIcon,
  iconRetinaUrl: markerIcon2x,
  shadowUrl: markerShadow,
});

function LocationMarker({ position, setPosition }: { position: [number, number] | null, setPosition: (pos: [number, number]) => void }) {
  useMapEvents({
    click(e) {
      setPosition([e.latlng.lat, e.latlng.lng]);
    },
  });

  return position === null ? null : (
    <Marker position={position} />
  );
}

interface MapPickerProps {
  label: string;
  value: [number, number] | null;
  onChange: (pos: [number, number]) => void;
}

export function MapPicker({ label, value, onChange }: MapPickerProps) {
  return (
    <div className="space-y-2">
      <label className="text-sm font-medium leading-none peer-disabled:cursor-not-allowed peer-disabled:opacity-70">
        {label} <span className="text-muted-foreground font-normal ml-1">(Click on map)</span>
      </label>
      <div className="h-[200px] w-full rounded-md border overflow-hidden relative z-0">
        <MapContainer 
          center={value || [40.7128, -74.0060]} 
          zoom={13} 
          scrollWheelZoom={false} 
          style={{ height: "100%", width: "100%" }}
        >
          <TileLayer
            attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
            url="https://{s}.basemaps.cartocdn.com/light_all/{z}/{x}/{y}{r}.png"
          />
          <LocationMarker position={value} setPosition={onChange} />
        </MapContainer>
      </div>
      {value && (
        <p className="text-xs text-muted-foreground">
          Selected: {value[0].toFixed(6)}, {value[1].toFixed(6)}
        </p>
      )}
    </div>
  );
}
