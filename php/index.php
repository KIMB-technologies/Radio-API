<?php
/** 
 * Radio-API
 * https://github.com/KIMB-technologies/Radio-API
 * 
 * (c) 2019 - 2026 KIMB-technologies 
 * https://github.com/KIMB-technologies/
 * 
 * released under the terms of GNU Public License Version 3
 * https://www.gnu.org/licenses/gpl-3.0.txt
 */
define('HAMARadio', 'Radio');
error_reporting( !empty($_ENV['DEV']) && $_ENV['DEV'] == 'dev' ? E_ALL : 0 );

/**
 * Loading
 */
require_once( __DIR__ . '/classes/autoload.php' );

/**
 * Get the URI, may be rewritten or in headers
 */
$uri = !empty( $_GET['uri'] ) && is_string($_GET['uri']) ? $_GET['uri'] : 'none';
if($uri === 'none' && isset($_SERVER['REQUEST_URI']) && is_string($_SERVER['REQUEST_URI'])){
	$pos = strpos($_SERVER['REQUEST_URI'], '?');
	$uri = trim($pos === false ? $_SERVER['REQUEST_URI'] : substr($_SERVER['REQUEST_URI'], 0, $pos));
}
if($uri === '/'){
	$uri = ''; // for better handling of root, some reverse proxies always add a slash, but we need to handle this as empty URI
}

// Login (old Radios try a 'login' before accessing the API)
if( preg_match('/^\/setupapp\/[A-Za-z0-9\-\_]+\/asp\/BrowseXML\/loginXML.asp/', $uri) === 1 && !isset( $_GET['mac'] )) {
	Output::sendAnswer('<EncryptedToken>3a3f5ac48a1dab4e</EncryptedToken>');
	die(); //will never be reached
}

/**
 * Authenticate the Radio, use mac or radioID of client
 */
$auth = new Auth();

/**
 * Check if IP valid (config based blocking of IPs/ domains)
 */ 
Config::checkAccess($auth->getClientID()); 

/**
 * Check the authentication and handle the routing
 */
$radioId = $auth->auth(true, $uri);
$router = new Router($radioId, $auth->getClientType());
$router->handleGet($uri);
?>