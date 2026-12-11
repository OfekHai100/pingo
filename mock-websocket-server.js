/**
 * Mock WebSocket Server for Testing
 * 
 * This is a simple WebSocket server that can be used for testing the WebSocket
 * functionality in the frontend application. It simulates device status changes
 * and alerts that would normally come from the backend.
 * 
 * To use:
 * 1. Install dependencies: npm install ws express cors
 * 2. Run: node mock-websocket-server.js
 * 3. Connect your frontend to ws://localhost:8080
 * 4. Login with username: "admin" and password: "admin"
 */

const WebSocket = require('ws');
const express = require('express');
const cors = require('cors');
const http = require('http');

// Create Express app for mock API
const app = express();

// Configure CORS with more specific options
app.use(cors({
  origin: '*', // Allow all origins
  methods: ['GET', 'POST', 'PUT', 'DELETE', 'OPTIONS'],
  allowedHeaders: ['Content-Type', 'Authorization']
}));

// Handle preflight requests
app.options('*', cors());

app.use(express.json());

// Mock login endpoint
app.post('/api/auth/login', (req, res) => {
  console.log('Received login request with body:', req.body);
  const { username, password } = req.body;
  
  console.log('Login attempt:', { username, password });
  
  // Check credentials
  if (username === 'admin' && password === 'admin') {
    // Return mock token and user data
    res.json({
      token: 'mock-jwt-token-for-testing',
      user: {
        id: 1,
        username: 'admin',
        role: 'admin',
        email: 'admin@example.com'
      }
    });
  } else {
    // Return error for invalid credentials
    res.status(401).json({
      message: 'Invalid username or password'
    });
  }
});

// Mock profile endpoint
app.get('/api/auth/me', (req, res) => {
  // Check for token in Authorization header
  const authHeader = req.headers.authorization;
  
  if (authHeader && authHeader.startsWith('Bearer mock-jwt-token-for-testing')) {
    // Return mock user data
    res.json({
      id: 1,
      username: 'admin',
      role: 'admin',
      email: 'admin@example.com'
    });
  } else {
    // Return error for invalid token
    res.status(401).json({
      message: 'Unauthorized'
    });
  }
});

// Mock dashboards endpoint
app.get('/api/dashboards', (req, res) => {
  res.json([
    { id: 1, name: 'Main Network', device_count: 5 },
    { id: 2, name: 'Server Room', device_count: 3 },
    { id: 3, name: 'Remote Office', device_count: 2 }
  ]);
});

// Create HTTP server
const server = http.createServer(app);

// Start HTTP server on port 3001
server.listen(3001, () => {
  console.log('Mock API server running on http://localhost:3001');
});

// Create WebSocket server

// Create WebSocket server and attach it to the HTTP server
const wss = new WebSocket.Server({ server });

// Store connected clients and their subscriptions
const clients = new Map();

console.log('Mock WebSocket server running on ws://localhost:3001');

// Handle new connections
wss.on('connection', (ws) => {
  console.log('Client connected');
  
  // Add client to our map with empty subscriptions
  clients.set(ws, { subscriptions: new Set() });
  
  // Handle messages from clients
  ws.on('message', (message) => {
    try {
      const data = JSON.parse(message);
      console.log('Received:', data);
      
      // Handle subscription requests
      if (data.type === 'subscribe' && data.dashboard_id) {
        const clientData = clients.get(ws);
        clientData.subscriptions.add(data.dashboard_id);
        console.log(`Client subscribed to dashboard ${data.dashboard_id}`);
        console.log('Current subscriptions:', [...clientData.subscriptions]);
      }
      
      // Handle unsubscribe requests
      if (data.type === 'unsubscribe' && data.dashboard_id) {
        const clientData = clients.get(ws);
        clientData.subscriptions.delete(data.dashboard_id);
        console.log(`Client unsubscribed from dashboard ${data.dashboard_id}`);
      }
      
    } catch (error) {
      console.error('Error processing message:', error);
    }
  });
  
  // Handle client disconnection
  ws.on('close', () => {
    console.log('Client disconnected');
    clients.delete(ws);
  });
  
  // Send welcome message
  ws.send(JSON.stringify({
    type: 'info',
    message: 'Connected to mock WebSocket server'
  }));
});

// Simulate device status changes every 5 seconds
setInterval(() => {
  const statuses = ['UP', 'DOWN', 'FLICKERING'];
  const dashboardId = Math.floor(Math.random() * 3) + 1; // Random dashboard 1-3
  const deviceId = Math.floor(Math.random() * 10) + 1; // Random device 1-10
  const newStatus = statuses[Math.floor(Math.random() * statuses.length)];
  
  const statusUpdate = {
    type: 'device_status_change',
    device_id: deviceId,
    dashboard_id: dashboardId,
    new_status: newStatus,
    timestamp: new Date().toISOString()
  };
  
  console.log('Sending status update:', statusUpdate);
  
  // Send to all clients subscribed to this dashboard
  clients.forEach((clientData, client) => {
    if (client.readyState === WebSocket.OPEN && clientData.subscriptions.has(dashboardId)) {
      client.send(JSON.stringify(statusUpdate));
    }
  });
}, 5000);

// Simulate random alerts every 15 seconds
setInterval(() => {
  const dashboardId = Math.floor(Math.random() * 3) + 1; // Random dashboard 1-3
  const deviceId = Math.floor(Math.random() * 10) + 1; // Random device 1-10
  const isCritical = Math.random() > 0.7; // 30% chance of critical alert
  
  const alertMessages = [
    'High packet loss detected',
    'Connection timeout',
    'Device unreachable',
    'Response time exceeding threshold',
    'Intermittent connection issues'
  ];
  
  const alert = {
    type: 'alert',
    id: Date.now(),
    device_id: deviceId,
    device_name: `Device ${deviceId}`,
    dashboard_id: dashboardId,
    message: alertMessages[Math.floor(Math.random() * alertMessages.length)],
    isCritical: isCritical, // Changed from is_critical to match frontend expectation
    timestamp: new Date().toISOString()
  };
  
  console.log('Sending alert:', alert);
  
  // Send to all clients subscribed to this dashboard
  clients.forEach((clientData, client) => {
    if (client.readyState === WebSocket.OPEN && clientData.subscriptions.has(dashboardId)) {
      client.send(JSON.stringify(alert));
    }
  });
}, 15000);