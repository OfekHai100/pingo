// Simple WebSocket test script

/**
 * This file contains manual test cases for WebSocket functionality.
 * These tests should be run manually in the browser console to verify
 * that WebSocket connections are working properly.
 */

const testWebSocketConnection = () => {
  console.log('Testing WebSocket connection...');
  
  // Check if WebSocket service is initialized
  if (window.app && window.app.$pinia) {
    const websocketService = window.app.$pinia._s.get('dashboard').$state.websocketService;
    
    if (websocketService) {
      console.log('WebSocket service found:', websocketService);
      console.log('Connection status:', websocketService.isConnected ? 'Connected' : 'Disconnected');
      console.log('Subscribed dashboards:', [...websocketService.subscribedDashboards]);
      return true;
    } else {
      console.error('WebSocket service not found in Pinia store');
      return false;
    }
  } else {
    console.error('App or Pinia not initialized');
    return false;
  }
};

// Test sending a message to the WebSocket server
const testSendMessage = (dashboardId) => {
  console.log(`Testing sending message for dashboard ${dashboardId}...`);
  
  if (window.app && window.app.$pinia) {
    const websocketService = window.app.$pinia._s.get('dashboard').$state.websocketService;
    
    if (websocketService && websocketService.isConnected) {
      try {
        websocketService.subscribeToDashboard(dashboardId);
        console.log(`Successfully subscribed to dashboard ${dashboardId}`);
        return true;
      } catch (error) {
        console.error('Error sending message:', error);
        return false;
      }
    } else {
      console.error('WebSocket not connected');
      return false;
    }
  } else {
    console.error('App or Pinia not initialized');
    return false;
  }
};

// Export test functions for use in browser console
window.testWebSocket = {
  testConnection: testWebSocketConnection,
  testSendMessage: testSendMessage
};

console.log('WebSocket test utilities loaded. Use window.testWebSocket.testConnection() to test connection.');