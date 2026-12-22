import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.util.*;
import java.util.Queue;
import java.util.LinkedList;
import java.util.StringTokenizer;
import java.lang.Math;
import java.io.*;

public class Main {
/********************************************************************************/
  public static class FastReader {
    BufferedReader br; StringTokenizer st;
    public FastReader(){br = new BufferedReader(new InputStreamReader(System.in));}
    String next() { while (st == null || !st.hasMoreElements()){
    try { st = new StringTokenizer(br.readLine());}
    catch (IOException e) { e.printStackTrace();}}
    return st.nextToken();} int nextInt(){ return Integer.parseInt(next());}
    long nextLong() { return Long.parseLong(next());}
    float nextFloat(){return Float.parseFloat(next());}
    double nextDouble() { return Double.parseDouble(next());}
    String nextLine() { String str = ""; try { str = br.readLine();}
    catch (IOException e) { e.printStackTrace(); } return str;}
  }
/*******************************************************************************/
  public static void main(String[] args){
    FastReader sc = new FastReader();
    int t = sc.nextInt();
    while(t-->0){
        int n = sc.nextInt();
        int[] arr = new int[n];
        long s = 0;
        for(int i = 0;i<n;i++){
            arr[i] = sc.nextInt();
            s += arr[i];
        }
        long count1 = 0 ;
        long count2 = 0;
        long d = s-1;
        for(int i = 0;i<n;i++){
            if(arr[i] == 0)
                count1++;
            if(arr[i] == 1)
                count2++;
        }
        int u = 0;
        for(int i = 0;i<n-1;i++){
            if((arr[i] == 0 && arr[i+1] == 0)||(arr[i] == 0 && arr[i+1] == 1)||(arr[i] == 1 && arr[i+1] == 0)||(arr[i] == 1 && arr[i+1] == 1))
            u++;
        }
        System.out.println(count1+count2+u);
    }
  }
}


